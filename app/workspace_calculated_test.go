// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"testing"

	"github.com/twigex/twigex/model"
)

func calculatedStore() *fakeDocumentStore {
	return &fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"qty":    {FieldType: "decimal"},
			"rate":   {FieldType: "decimal"},
			"amount": {FieldType: "calculations", Formula: expression("[qty] * [rate]")},
			"when":   {FieldType: "calculations", Formula: expression("[nothere] + 1")},
		},
	}}
}

var calculatedHeaders = []model.WorkspaceHeaders{
	{Name: "qty", HeaderUsage: "decimal"},
	{Name: "rate", HeaderUsage: "decimal"},
	{Name: "amount", HeaderUsage: "calculations"},
	{Name: "when", HeaderUsage: "calculations"},
}

func TestRowsCarryTheValuesTheServerWorksOutForCalculatedFields(t *testing.T) {
	a := &App{}
	a.Store.Workspace = calculatedStore()
	rows := []map[string]interface{}{
		{"id": "r1", "qty": "2.00", "rate": "10.50", "amount": nil, "when": "stored"},
		{"id": "r2", "qty": "3.00", "rate": "2.00", "amount": "stale", "when": nil},
	}

	a.withCalculatedValues(context.Background(), "t1", calculatedHeaders, rows)

	if rows[0]["amount"] != "21" || rows[1]["amount"] != "6" {
		t.Errorf("amounts = %v and %v, want 21 and 6, a row added in the grid and a stale one", rows[0]["amount"], rows[1]["amount"])
	}

	if rows[0]["when"] != "stored" {
		t.Errorf("a calculation the server does not work out = %v, want what is stored", rows[0]["when"])
	}
}

func TestRowsOfATableWithoutCalculationsAreNotReadAgain(t *testing.T) {
	a := &App{}
	rows := []map[string]interface{}{{"id": "r1", "qty": "2.00"}}

	a.withCalculatedValues(context.Background(), "t1", calculatedHeaders[:2], rows)

	if len(rows[0]) != 2 {
		t.Errorf("row = %v, want it unchanged, with no read of the table's fields", rows[0])
	}
}

func TestTheTaskExportWritesACalculatedFieldsValue(t *testing.T) {
	a := &App{}
	a.Store.Workspace = calculatedStore()
	headers := map[string]model.WorkspaceHeaders{}
	for _, h := range calculatedHeaders {
		headers[h.Name] = h
	}

	e := &TaskExport{a: a, columns: []string{"qty", "amount"}, labels: []string{"Qty", "Amount"}, dateLayout: "2006-01-02", tableNames: map[string]string{}}
	table := taskExportTable{table: model.WorkspaceTable{ID: "t1"}, headers: headers, list: calculatedHeaders}

	var buf bytes.Buffer
	out := csv.NewWriter(&buf)
	err := e.writeChunk(context.Background(), out, table, []map[string]interface{}{{"id": "r1", "qty": "2.00", "rate": "10.50", "amount": nil}})
	if err != nil {
		t.Fatal(err)
	}

	out.Flush()
	if got := buf.String(); got != "2.00,21\n" {
		t.Errorf("export wrote %q, want %q", got, "2.00,21\n")
	}
}

func TestManyRowsAreWorkedOutAtOnceWithTheSameValues(t *testing.T) {
	a := &App{}
	a.Store.Workspace = calculatedStore()
	rows := make([]map[string]interface{}, 2000)
	for i := range rows {
		rows[i] = map[string]interface{}{"id": fmt.Sprint(i), "qty": fmt.Sprintf("%d.00", i), "rate": "2.00", "amount": nil}
	}

	a.withCalculatedValues(context.Background(), "t1", calculatedHeaders, rows)

	for i, row := range rows {
		if want := fmt.Sprint(i * 2); row["amount"] != want {
			t.Fatalf("row %d amount = %v, want %s", i, row["amount"], want)
		}
	}
}

func TestACalculationChainIsWorkedOutWhateverOrderItsColumnsAreNamed(t *testing.T) {
	a := &App{}
	a.Store.Workspace = &fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"qty": {FieldType: "decimal"},
			"a":   {FieldType: "calculations", Formula: expression("[b] + 1")},
			"b":   {FieldType: "calculations", Formula: expression("[c] * 2")},
			"c":   {FieldType: "calculations", Formula: expression("[qty] + 3")},
		},
	}}

	headers := []model.WorkspaceHeaders{
		{Name: "qty", HeaderUsage: "decimal"},
		{Name: "a", HeaderUsage: "calculations"},
		{Name: "b", HeaderUsage: "calculations"},
		{Name: "c", HeaderUsage: "calculations"},
	}

	rows := []map[string]interface{}{{"id": "r1", "qty": "1", "a": nil, "b": nil, "c": nil}}
	a.withCalculatedValues(context.Background(), "t1", headers, rows)

	if rows[0]["c"] != "4" || rows[0]["b"] != "8" || rows[0]["a"] != "9" {
		t.Errorf("c, b, a = %v, %v, %v, want 4, 8, 9", rows[0]["c"], rows[0]["b"], rows[0]["a"])
	}
}

func TestAnAdvancedCalculationReadsTheRowsNameAsTheGridDoes(t *testing.T) {
	a := &App{}
	a.Store.Workspace = &fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"customer": {FieldType: "text"},
			"label":    {FieldType: "calculations", Formula: expression(`[name] & " / " & [customer]`)},
		},
	}}

	got := documentRules{a}.Calculate(context.Background(), "t1", []map[string]any{{"id": "r1", "name": "ORD-2", "customer": "Bob", "label": nil}})

	if got[0]["label"] != "ORD-2 / Bob" {
		t.Errorf("label = %q, want %q", got[0]["label"], "ORD-2 / Bob")
	}
}
