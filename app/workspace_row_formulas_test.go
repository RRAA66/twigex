// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

type rowFormulaStore struct {
	fakeDocumentStore
	metaReads int
	refreshed map[string][][]string
	batches   int
}

func (s *rowFormulaStore) GetTableHeaderMeta(_ context.Context, tableID string) (*model.TableHeaderMeta, error) {
	s.metaReads++
	if tableID != "t-orders" {
		return &model.TableHeaderMeta{}, nil
	}

	return s.meta, nil
}

func (s *rowFormulaStore) GetCalculatedTableIDs(context.Context) ([]string, error) {
	return []string{"t-empty", "t-orders"}, nil
}

func (s *rowFormulaStore) GetOptionTableField(_ context.Context, optionTableID string) (string, string, error) {
	if optionTableID == "t-priority" {
		return "t-orders", "priority", nil
	}

	return "", "", nil
}

// RefreshStoredValues pages through three batches of a table.
func (s *rowFormulaStore) RefreshStoredValues(_ context.Context, tableID string, fields []string, after string, _ int) (string, error) {
	s.batches++
	if after == "" {
		s.refreshed[tableID] = append(s.refreshed[tableID], fields)
	}

	return map[string]string{"": "r500", "r500": "r1000"}[after], nil
}

func rowFormulaApp() (*App, *rowFormulaStore) {
	s := &rowFormulaStore{refreshed: map[string][][]string{}, fakeDocumentStore: fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"price":    {FieldType: "decimal"},
			"qty":      {FieldType: "number"},
			"priority": {FieldType: "single select"},
			"client":   {FieldType: "link"},
			"owed":     {FieldType: "calculations", Formula: rollupFormula("SUM")},
			"total":    {FieldType: "calculations", Formula: expression("[price] * [qty]")},
			"vat":      {FieldType: "calculations", Formula: expression("ROUND([total] * 0.21, 2)")},
			"label":    {FieldType: "calculations", Formula: expression(`UPPER([priority]) & " " & [name]`)},
			"both":     {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "SUM", Args: []model.FormulaArg{{Type: "field", Value: "price"}, {Type: "field", Value: "qty"}}}},
			"age":      {FieldType: "calculations", Formula: expression("TODAY() - [start_date]")},
			"today":    {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "TODAY"}},
			"who":      {FieldType: "calculations", Formula: expression("[client]")},
			"left":     {FieldType: "calculations", Formula: expression("[owed] - [total]")},
			"leftTwo":  {FieldType: "calculations", Formula: expression("[left] * 2")},
			"stale":    {FieldType: "calculations", Formula: expression("IF([age] > 30, [total], 0)")},
		},
		Links:        map[string]string{"priority": "t-priority", "client": "t-clients"},
		LinkedTables: map[string]model.LinkedTableMeta{"t-priority": {SingleSelect: true}, "t-clients": {}},
	}}}
	a := readAccessApp(nil)
	a.Store.Workspace = s

	return a, s
}

func TestOnlyCalculationsThatReadTheirOwnRowAreStoredBySaves(t *testing.T) {
	a, _ := rowFormulaApp()

	got := slices.Sorted(slices.Values(a.rowFormulasOf(context.Background(), "t-orders")))
	if want := []string{"both", "label", "total", "vat"}; !slices.Equal(got, want) {
		t.Errorf("row formulas = %v, want %v", got, want)
	}
}

func TestATablesRowFormulasAreReadAgainOnlyOnceAFieldChanged(t *testing.T) {
	a, s := rowFormulaApp()
	ctx := context.Background()

	a.rowFormulasOf(ctx, "t-orders")
	a.rowFormulasOf(ctx, "t-orders")
	if s.metaReads != 1 {
		t.Fatalf("fields read %d times, want once", s.metaReads)
	}

	s.meta.Fields["vat"] = model.WorkspaceFieldData{FieldType: "calculations", Formula: expression("[owed] * 0.21")}
	a.forgetRowFormulas("t-orders")

	if got := a.rowFormulasOf(ctx, "t-orders"); slices.Contains(got, "vat") || s.metaReads != 2 {
		t.Errorf("after the change: %v read %d times, want vat read on read and the fields read again", got, s.metaReads)
	}
}

func TestRenamingAnOptionStoresAgainTheRowFormulasThatReadIt(t *testing.T) {
	a, s := rowFormulaApp()

	a.storeOptionReadersAgain(context.Background(), "ws", "t-priority")

	if got := s.refreshed["t-orders"]; len(got) != 1 || !slices.Equal(got[0], []string{"label"}) {
		t.Errorf("stored again %v, want only [label]", got)
	}
}

func TestEveryTablesRowFormulasAreStoredInBatches(t *testing.T) {
	a, s := rowFormulaApp()

	if err := a.storeRowFormulas(context.Background()); err != nil {
		t.Fatal(err)
	}

	if _, has := s.refreshed["t-empty"]; has {
		t.Errorf("a table without row formulas was stored again")
	}

	if got := s.refreshed["t-orders"]; len(got) != 1 || len(got[0]) != 4 || s.batches != 3 {
		t.Errorf("stored %v in %d batches, want the 4 row formulas in 3", got, s.batches)
	}
}

func TestASortByACalculationOrdersItsNumbersByValue(t *testing.T) {
	known := func(string) bool { return true }
	calculated := func(name string) bool { return name == "total" }

	got := buildSortSQL([]model.SortParam{{Field: "total", Direction: "desc"}, {Field: "name"}}, known, calculated, nil, nil)
	want := "ORDER BY CAST(NULLIF(main.`total`, '') AS DECIMAL(30,6)) DESC, main.`total` DESC, main.`name` ASC, main.id ASC"
	if got != want {
		t.Errorf("sort = %q\nwant  %q", got, want)
	}
}
