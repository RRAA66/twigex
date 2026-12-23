// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"os"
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

func (s *rowFormulaStore) GetTableName(tableID string) (string, error) {
	return tableID, nil
}

func (s *rowFormulaStore) GetRollupTables(_ context.Context, tableID string) ([]string, error) {
	if tableID == "t-i" {
		return []string{"t-orders"}, nil
	}

	return nil, nil
}

func (s *rowFormulaStore) EnsureTypedColumns(context.Context, string, []string) error {
	return nil
}

func (s *rowFormulaStore) GetCalculatedTableIDs(context.Context) ([]string, error) {
	return []string{"t-empty", "t-orders"}, nil
}

func (s *rowFormulaStore) GetOptionTableField(_ context.Context, optionTableID string) (string, string, error) {
	if optionTableID == "t-priority" {
		return "t-orders", "priority", nil
	}

	if optionTableID == "t-status" {
		return "t-i", "total", nil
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

func TestOnlyCalculationsThatReadTheirOwnRowItsLinksAndRollupsAreStoredBySaves(t *testing.T) {
	a, _ := rowFormulaApp()

	got := slices.Sorted(slices.Values(a.rowFormulasOf(context.Background(), "t-orders")))
	if want := []string{"both", "label", "left", "leftTwo", "owed", "total", "vat", "who"}; !slices.Equal(got, want) {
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

	s.meta.Fields["vat"] = model.WorkspaceFieldData{FieldType: "calculations", Formula: expression("[age] * 0.21")}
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

// An option deleted clears the field of the rows that held it without a
// save, so the rollups of other tables that read the field are stored again.
func TestDeletingAnOptionStoresAgainTheRollupsThatReadItsField(t *testing.T) {
	a, s := rowFormulaApp()

	a.storeOptionReadersAgain(context.Background(), "ws", "t-status")

	got := s.refreshed["t-orders"]
	if len(got) != 1 || !slices.Equal(slices.Sorted(slices.Values(got[0])), []string{"left", "leftTwo", "owed"}) {
		t.Errorf("stored again %v, want the rollup owed and what reads it", got)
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

	if got := s.refreshed["t-orders"]; len(got) != 1 || len(got[0]) != 8 || s.batches != 3 {
		t.Errorf("stored %v in %d batches, want the 8 row formulas in 3", got, s.batches)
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

func lookupFormula() *model.FormulaSpec {
	return &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: "t-products"}, {Type: "link", Value: "product"}, {Type: "source", Value: "price"}, {Type: "op", Value: "LOOKUP"},
	}}
}

func lookupMeta() *model.TableHeaderMeta {
	return &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"qty":     {FieldType: "number"},
			"product": {FieldType: "link"},
			"unit":    {FieldType: "calculations", Formula: lookupFormula()},
			"amount":  {FieldType: "calculations", Formula: expression("[qty] * [unit]")},
			"owed":    {FieldType: "calculations", Formula: rollupFormula("SUM")},
			"left":    {FieldType: "calculations", Formula: expression("[owed] - [amount]")},
		},
		Links:        map[string]string{"product": "t-products"},
		LinkedTables: map[string]model.LinkedTableMeta{"t-products": {}},
	}
}

func TestALookupAndTheCalculationsOverItAreStoredBySaves(t *testing.T) {
	a := &App{}
	a.Store.Workspace = &fakeDocumentStore{meta: lookupMeta()}

	got := slices.Sorted(slices.Values(a.rowFormulasOf(context.Background(), "t-lines")))
	if want := []string{"amount", "left", "owed", "unit"}; !slices.Equal(got, want) {
		t.Errorf("row formulas = %v, want %v", got, want)
	}
}

func TestASaveWorksACalculationOutFromTheValueItsLookupReads(t *testing.T) {
	s := &rollupStore{fakeDocumentStore: fakeDocumentStore{meta: lookupMeta()}}
	a := &App{}
	a.Store.Workspace = s
	rows := []map[string]any{{"id": "c1", "qty": "2", "amount": nil, "left": nil}}

	got := documentRules{a}.Calculate(context.Background(), "t-lines", rows)

	if got[0]["unit"] != "14.5" || got[0]["amount"] != "29" || got[0]["left"] != "-14.5" {
		t.Errorf("calculated %v, want unit 14.5, amount 29 and left 14.5 - 29", got[0])
	}

	if _, has := got[0]["owed"]; !has {
		t.Errorf("a save left out the rollup owed: %v", got[0])
	}

	if _, has := rows[0]["unit"]; has {
		t.Errorf("the saved row was changed: %v", rows[0])
	}
}

// doneMigrations has run the named jobs and records the ones run since.
type doneMigrations struct {
	done []string
}

func (m *doneMigrations) Create(name string) error {
	m.done = append(m.done, name)
	return nil
}

func (m *doneMigrations) IsMigrated(name string) (bool, error) {
	return slices.Contains(m.done, name), nil
}

// A server that stored its row formulas before lookups were among them
// stores them once more, so the lookups and what reads them are filled.
func TestAServerThatStoredItsRowFormulasStoresThemOnceMoreForLookups(t *testing.T) {
	a, s := rowFormulaApp()
	migrations := &doneMigrations{done: []string{"app_row_formulas_stored", "rollups_stored"}}
	a.Store.Migrations = migrations

	a.StoreRowFormulasOnce()
	a.StoreRowFormulasOnce()

	if got := len(s.refreshed["t-orders"]); got != 1 {
		t.Errorf("the row formulas were stored %d times, want once", got)
	}
}

// A server that stored its row formulas without the row's built-in columns
// stores them once more, so the calculations that read them are filled.
func TestAServerThatStoredItsRowFormulasStoresThemOnceMoreForTheBuiltInColumns(t *testing.T) {
	a, s := rowFormulaApp()
	a.Store.Migrations = &doneMigrations{done: []string{"app_row_formulas_stored", "app_row_formulas_stored_with_lookups", "app_row_formulas_stored_with_name",
		"rollups_stored"}}

	a.StoreRowFormulasOnce()
	a.StoreRowFormulasOnce()

	if got := len(s.refreshed["t-orders"]); got != 1 {
		t.Errorf("the row formulas were stored %d times, want once", got)
	}
}

// A server that stored its row formulas before the calculations over
// rollups were among them stores them once more, so those are filled.
func TestAServerThatStoredItsRowFormulasStoresThemOnceMoreForRollups(t *testing.T) {
	a, s := rowFormulaApp()
	a.Store.Migrations = &doneMigrations{done: []string{"app_row_formulas_stored", "app_row_formulas_stored_with_lookups",
		"app_row_formulas_stored_with_name", "app_row_formulas_stored_with_built_in_columns", "rollups_stored"}}

	a.StoreRowFormulasOnce()
	a.StoreRowFormulasOnce()

	if got := len(s.refreshed["t-orders"]); got != 1 {
		t.Errorf("the row formulas were stored %d times, want once", got)
	}
}

// A server whose lookups or rollups changed formula without storing what
// reads them again stores its row formulas once more, so those are right.
func TestAServerThatStoredItsRowFormulasStoresThemOnceMoreAfterLookupAndRollupChanges(t *testing.T) {
	a, s := rowFormulaApp()
	a.Store.Migrations = &doneMigrations{done: []string{"app_row_formulas_stored", "app_row_formulas_stored_with_lookups",
		"app_row_formulas_stored_with_name", "app_row_formulas_stored_with_built_in_columns", "app_row_formulas_stored_with_rollups", "rollups_stored"}}

	a.StoreRowFormulasOnce()
	a.StoreRowFormulasOnce()

	if got := len(s.refreshed["t-orders"]); got != 1 {
		t.Errorf("the row formulas were stored %d times, want once", got)
	}
}

// A server stores its rollups, and what reads them, once, and reads them as
// stored from then on.
func TestAServerStoresItsRollupsOnceAndThenReadsThemAsStored(t *testing.T) {
	a, s := rowFormulaApp()
	a.Store.Migrations = &doneMigrations{done: []string{"app_row_formulas_stored_with_blank_dates", "lookups_of_every_linked_row"}}

	a.StoreRowFormulasOnce()
	if a.rollupsStored.Load() != true {
		t.Errorf("the rollups are not read as stored after they were stored")
	}

	a.StoreRowFormulasOnce()

	got := s.refreshed["t-orders"]
	if len(got) != 1 || !slices.Equal(slices.Sorted(slices.Values(got[0])), []string{"left", "leftTwo", "owed"}) {
		t.Errorf("stored again %v, want the rollup owed and what reads it, once", got)
	}
}

// oneRollupStore gives its rollup's value for the row r1.
type oneRollupStore struct {
	fakeDocumentStore
	value model.RollupValues
}

func (s *oneRollupStore) GetRollupValues(_ context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	out := make([]model.RollupValues, len(q.Rollups))
	for i := range out {
		out[i] = s.value
	}

	return out, nil
}

// A save stores a calculation over a rollup as the grid shows it, from the
// rollup as its cell shows it. The vectors are shared with
// frontend/src/utils/projects/__tests__/rollupCalcVectors.spec.js.
func TestAStoredCalculationReadsARollupAsTheGridDoes(t *testing.T) {
	raw, err := os.ReadFile("testdata/rollup_calc_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []struct {
		Name   string `json:"name"`
		Rollup struct {
			Op      string `json:"op"`
			Value   string `json:"value"`
			Numeric bool   `json:"numeric"`
		} `json:"rollup"`
		Shown   string            `json:"shown"`
		Formula model.FormulaSpec `json:"formula"`
		Row     map[string]any    `json:"row"`
		Want    string            `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			if got := rollupText(v.Rollup.Op, v.Rollup.Value, v.Rollup.Numeric); got != v.Shown {
				t.Fatalf("the rollup shows %q, want %q", got, v.Shown)
			}

			s := &oneRollupStore{fakeDocumentStore: fakeDocumentStore{meta: &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
				"qty":   {FieldType: "decimal"},
				"total": {FieldType: "calculations", Formula: rollupFormula(v.Rollup.Op)},
				"out":   {FieldType: "calculations", Formula: &v.Formula},
			}}}}
			if v.Rollup.Value != "" {
				s.value = model.RollupValues{Values: map[string]string{"r1": v.Rollup.Value}, Numeric: v.Rollup.Numeric}
			}

			a := &App{}
			a.Store.Workspace = s

			row := map[string]any{"id": "r1", "out": nil}
			for name, value := range v.Row {
				row[name] = value
			}

			got := documentRules{a}.Calculate(context.Background(), "t1", []map[string]any{row})
			if got[0]["out"] != v.Want {
				t.Errorf("stored %q, want %q", got[0]["out"], v.Want)
			}
		})
	}
}
