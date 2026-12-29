// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/twigex/twigex/model"
)

// setupRollups builds customers c1..c3 and invoices linking to them through
// the invoices' "customer" field: c1 has i1 (10.50), i2 (4) and a deleted i3,
// c2 has i4 (no total) and c3 has none.
func setupRollups(t *testing.T) *workspaceRepository {
	t.Helper()
	requireDB(t)
	cleanTables(t, "workspace_tables", "workspace_relationships", "workspace_fields")

	createDynamicTable(t, "zz_roll_c", createTaskTable)
	createDynamicTable(t, "zz_roll_i", createTaskTable)
	createDynamicTable(t, "zz_roll_ic", func(w *workspaceRepository, name string) error {
		tx, err := w.Db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := w.createLinkTableDDLTx(tx, name); err != nil {
			return err
		}

		return tx.Commit()
	})
	mustExec(t, "ALTER TABLE zz_roll_i ADD COLUMN total VARCHAR(50), ADD COLUMN issued VARCHAR(20)")

	for _, tbl := range []struct{ id, name, parent string }{{"t-c", "zz_roll_c", ""}, {"t-i", "zz_roll_i", ""}, {"l-ic", "zz_roll_ic", "t-c"}} {
		mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
			VALUES (?, 'ws', ?, '', 0, 0, ?, 0, '', '', 0)`, tbl.id, tbl.name, tbl.parent)
	}

	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, deleted_at)
		VALUES ('r1', 'ws', 't-i', 'l-ic', 'customer', 1, 0)`)
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at)
		VALUES ('f1', 'ws', 't-i', 'total', 'Total', 'calculations', 1, 0), ('f2', 'ws', 't-i', 'issued', 'Issued', 'date', 2, 0)`)

	for _, id := range []string{"c1", "c2", "c3"} {
		mustExec(t, "INSERT INTO zz_roll_c (id, name, deleted_at) VALUES (?, ?, 0)", id, "customer "+id)
	}

	for _, inv := range []struct {
		id, total, issued, customer string
		deleted                     int
	}{
		{"i1", "10.50", "2026-03-01", "c1", 0},
		{"i2", "4", "2026-05-01", "c1", 0},
		{"i3", "100", "2026-09-01", "c1", 1},
		{"i4", "", "2026-02-01", "c2", 0},
	} {
		mustExec(t, "INSERT INTO zz_roll_i (id, name, total, issued, deleted_at) VALUES (?, ?, NULLIF(?, ''), ?, ?)", inv.id, "invoice "+inv.id, inv.total, inv.issued, inv.deleted)
		mustExec(t, "INSERT INTO zz_roll_ic (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES (UUID(), 't-i', ?, 'l-ic', ?)", inv.id, inv.customer)
	}

	return &workspaceRepository{Db: testDB}
}

func TestRollupValuesAreWorkedOutFromTheLinkedLiveRows(t *testing.T) {
	w := setupRollups(t)
	ids := []string{"c1", "c2", "c3"}

	cases := []struct {
		name    string
		rollup  model.RollupSpec
		want    map[string]string
		numeric bool
	}{
		{"sum", model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "SUM"}, map[string]string{"c1": "14.5", "c2": ""}, true},
		{"average ignores an empty total", model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "AVERAGE"}, map[string]string{"c1": "7.25"}, true},
		{"min", model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "MIN"}, map[string]string{"c1": "4"}, true},
		{"max of a date", model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "issued", Op: "MAX"}, map[string]string{"c1": "2026-05-01", "c2": "2026-02-01"}, false},
		{"count", model.RollupSpec{TableID: "t-i", LinkField: "customer", Op: "COUNT"}, map[string]string{"c1": "2", "c2": "1"}, true},
		{"count of filled counts only the totals that are there", model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "COUNTA"}, map[string]string{"c1": "2", "c2": "0"}, true},
		{"count of different values", model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "issued", Op: "COUNT_DISTINCT"}, map[string]string{"c1": "2", "c2": "1"}, true},
		{"join lists the values in order", model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "name", Op: "JOIN"}, map[string]string{"c1": "invoice i1, invoice i2", "c2": "invoice i4"}, false},
	}

	for _, tc := range cases {
		all, err := w.GetRollupValues(context.Background(), model.RollupQuery{TableID: "t-c", Rollups: []model.RollupSpec{tc.rollup}, RowIDs: ids})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		got, numeric := all[0].Values, all[0].Numeric

		if numeric != tc.numeric {
			t.Errorf("%s: numeric = %v, want %v", tc.name, numeric, tc.numeric)
		}

		for id, want := range tc.want {
			if want == "" {
				if _, has := got[id]; has {
					t.Errorf("%s: %s = %q, want none", tc.name, id, got[id])
				}

				continue
			}

			if n, err := strconv.ParseFloat(want, 64); err == nil && tc.numeric {
				if g, err := strconv.ParseFloat(got[id], 64); err != nil || g != n {
					t.Errorf("%s: %s = %q, want %q", tc.name, id, got[id], want)
				}

				continue
			}

			if got[id] != want {
				t.Errorf("%s: %s = %q, want %q", tc.name, id, got[id], want)
			}
		}

		if _, has := got["c3"]; has {
			t.Errorf("%s: c3 has no linked rows but got %q", tc.name, got["c3"])
		}
	}
}

func TestARollupLookupShowsTheFieldOfTheRowPicked(t *testing.T) {
	w := setupRollups(t)
	all, err := w.GetRollupValues(context.Background(), model.RollupQuery{
		TableID: "t-i", Rollups: []model.RollupSpec{{TableID: "t-c", LinkField: "customer", SourceField: "name", Op: "LOOKUP"}}, RowIDs: []string{"i1", "i4"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := all[0].Values
	if got["i1"] != "customer c1" || got["i4"] != "customer c2" {
		t.Errorf("lookup = %v; want each invoice's customer's name", got)
	}
}

func TestALookupOfARowLinkedToSeveralShowsEachOfTheirValues(t *testing.T) {
	w := setupRollups(t)
	mustExec(t, "INSERT INTO zz_roll_ic (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES (UUID(), 't-i', 'i1', 'l-ic', 'c3')")
	mustExec(t, "UPDATE zz_roll_c SET name = 'Acme' WHERE id = 'c3'")

	all, err := w.GetRollupValues(context.Background(), model.RollupQuery{
		TableID: "t-i", Rollups: []model.RollupSpec{{TableID: "t-c", LinkField: "customer", SourceField: "name", Op: "LOOKUP"}}, RowIDs: []string{"i1", "i4"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := all[0].Values
	if got["i1"] != "Acme, customer c1" || got["i4"] != "customer c2" {
		t.Errorf("lookup = %v; want both customers of i1, joined in order, and i4's one", got)
	}
}

func TestRollupSourcesListTheTablesThatLinkHereAndTheOnesLinkedTo(t *testing.T) {
	w := setupRollups(t)

	here, err := w.GetRollupSources(context.Background(), "t-c")
	if err != nil || len(here) != 1 || here[0].TableID != "t-i" || here[0].LinkField != "customer" || here[0].Lookup || len(here[0].Fields) != 3 {
		t.Errorf("sources of customers = %+v, %v; want invoices through customer with its 3 fields", here, err)
	}

	from, err := w.GetRollupSources(context.Background(), "t-i")
	if err != nil || len(from) != 1 || from[0].TableID != "t-c" || !from[0].Lookup {
		t.Errorf("sources of invoices = %+v, %v; want a lookup of customers", from, err)
	}
}

func TestRollupSourcesLeaveOutARollupOverRowsAsItIsNotStored(t *testing.T) {
	w := setupRollups(t)
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at, formula)
		VALUES ('f9', 'ws', 't-c', 'billed', 'Billed', 'calculations', 3, 0,
		'{"type":"rollup","name":"ROLLUP","args":[{"type":"table","value":"t-i"},{"type":"link","value":"customer"},{"type":"source","value":"total"},{"type":"op","value":"SUM"}]}'),
		('f10', 'ws', 't-i', 'who', 'Who', 'calculations', 3, 0,
		'{"type":"rollup","name":"ROLLUP","args":[{"type":"table","value":"t-c"},{"type":"link","value":"customer"},{"type":"source","value":"name"},{"type":"op","value":"LOOKUP"}]}')`)

	names := func(tableID string) []string {
		sources, err := w.GetRollupSources(context.Background(), tableID)
		if err != nil || len(sources) != 1 {
			t.Fatalf("sources of %s = %+v, %v", tableID, sources, err)
		}

		var out []string
		for _, f := range sources[0].Fields {
			out = append(out, f.Name)
		}

		return out
	}

	if got := names("t-i"); slices.Contains(got, "billed") {
		t.Errorf("customer fields offered to invoices = %v; want no billed, a SUM worked out on read", got)
	}

	if got := names("t-c"); !slices.Contains(got, "who") {
		t.Errorf("invoice fields offered to customers = %v; want who, a stored lookup", got)
	}
}

func TestRollupSourcesPairTheTwoSidesOfOneLink(t *testing.T) {
	w := setupRollups(t)

	for _, tbl := range []struct{ id, name, parent, both, second string }{
		{"pa", "zz_pair_a", "", "0", ""},
		{"pb", "zz_pair_b", "", "0", ""},
		{"pc", "zz_pair_c", "", "0", ""},
		{"pd", "zz_pair_d", "", "0", ""},
		{"j-ab", "zz_pair_ab", "pb", "1", "j-ba"},
		{"j-ba", "zz_pair_ba", "pa", "1", "j-ab"},
		{"j-ac1", "zz_pair_ac1", "pc", "0", "not-set"},
		{"j-ac2", "zz_pair_ac2", "pc", "0", "not-set"},
		{"j-da", "zz_pair_da", "pa", "0", "not-set"},
	} {
		mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
			VALUES (?, 'ws', ?, '', 0, 0, ?, ?, ?, '', 0)`, tbl.id, tbl.name, tbl.parent, tbl.both, tbl.second)
	}

	for _, rel := range []struct{ id, table, junction, field string }{
		{"pr1", "pa", "j-ab", "bs"},
		{"pr2", "pb", "j-ba", "as"},
		{"pr3", "pa", "j-ac1", "first_c"},
		{"pr4", "pa", "j-ac2", "second_c"},
		{"pr5", "pd", "j-da", "to_a"},
	} {
		mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, deleted_at)
			VALUES (?, 'ws', ?, ?, ?, 1, 0)`, rel.id, rel.table, rel.junction, rel.field)
	}

	sources, err := w.GetRollupSources(context.Background(), "pa")
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range sources {
		if s.PairKey == "" {
			t.Errorf("%s through %s has no pair_key", s.TableID, s.LinkField)
		}
	}

	if len(sources) != 5 {
		t.Fatalf("sources = %+v; want 5", sources)
	}

	byField := map[string]string{}
	for _, s := range sources {
		byField[s.LinkField] = s.PairKey
	}

	if byField["bs"] != byField["as"] {
		t.Errorf("mirrored sides have keys %q and %q; want the same", byField["bs"], byField["as"])
	}

	seen := map[string]string{}
	for _, field := range []string{"bs", "first_c", "second_c", "to_a"} {
		if other, dup := seen[byField[field]]; dup {
			t.Errorf("%s and %s share the key %q; want different", field, other, byField[field])
		}

		seen[byField[field]] = field
	}
}

func TestRollupsOverTheSameLinkAreReadTogetherInTheOrderAsked(t *testing.T) {
	w := setupRollups(t)
	link := model.RollupSpec{TableID: "t-i", LinkField: "customer"}
	sum, count, last := link, link, link
	sum.Op, sum.SourceField = "SUM", "total"
	count.Op = "COUNT"
	last.Op, last.SourceField = "MAX", "issued"

	all, err := w.GetRollupValues(context.Background(), model.RollupQuery{TableID: "t-c", Rollups: []model.RollupSpec{last, sum, count}, RowIDs: []string{"c1", "c2"}})
	if err != nil || len(all) != 3 {
		t.Fatalf("got %v, %v; want 3 results", all, err)
	}

	if all[0].Values["c1"] != "2026-05-01" || all[0].Numeric || all[2].Values["c1"] != "2" || !all[2].Numeric {
		t.Errorf("results out of order or mistyped: %+v", all)
	}

	if g, _ := strconv.ParseFloat(all[1].Values["c1"], 64); g != 14.5 {
		t.Errorf("sum = %q, want 14.5", all[1].Values["c1"])
	}
}

func TestARollupCountsOnlyTheLinkedRowsTheScopeKeeps(t *testing.T) {
	w := setupRollups(t)
	rollups := []model.RollupSpec{
		{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "SUM"},
		{TableID: "t-i", LinkField: "customer", Op: "COUNT"},
	}

	cases := map[string]struct {
		scope      model.SQLFilter
		sum, count string
	}{
		"no scope":                  {model.SQLFilter{}, "14.5", "2"},
		"a record limit":            {model.SQLFilter{SQL: "main.id IN (?)", Args: []any{"i1"}}, "10.5", "1"},
		"an unqualified owner rule": {model.SQLFilter{SQL: "`name` = ?", Args: []any{"invoice i2"}}, "4", "1"},
		"nothing shown":             {model.SQLFilter{SQL: "1 = 0"}, "", ""},
	}

	kept := fewScopedRows
	t.Cleanup(func() { fewScopedRows = kept })

	for _, few := range []int{kept, 0} {
		fewScopedRows = few
		for name, tc := range cases {
			name = fmt.Sprintf("%s, read from at most %d scoped rows", name, few)
			got, err := w.GetRollupValues(context.Background(), model.RollupQuery{
				TableID: "t-c", Rollups: rollups, RowIDs: []string{"c1"}, Scope: map[string]model.SQLFilter{"t-i": tc.scope},
			})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			if g := got[0].Values["c1"]; g != tc.sum {
				if f, err := strconv.ParseFloat(g, 64); tc.sum == "" || err != nil || strconv.FormatFloat(f, 'f', -1, 64) != tc.sum {
					t.Errorf("%s: sum = %q, want %q", name, g, tc.sum)
				}
			}

			if g := got[1].Values["c1"]; g != tc.count {
				t.Errorf("%s: count = %q, want %q", name, g, tc.count)
			}
		}
	}
}

func TestRollupParentsAreTheRowsWhoseRollupsReadTheChangedRows(t *testing.T) {
	w := setupRollups(t)
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at, formula)
		VALUES ('f9', 'ws', 't-c', 'billed', 'Billed', 'calculations', 3, 0,
		'{"type":"rollup","name":"ROLLUP","args":[{"type":"table","value":"t-i"},{"type":"link","value":"customer"},{"type":"source","value":"total"},{"type":"op","value":"SUM"}]}')`)

	parents := func(table string, ids ...string) map[string][]string {
		t.Helper()
		got, err := w.GetRollupParents(context.Background(), table, ids)
		if err != nil {
			t.Fatal(err)
		}

		return got
	}

	if got := parents("t-i", "i1", "i2", "i4"); len(got["t-c"]) != 2 {
		t.Errorf("parents of i1, i2, i4 = %v, want c1 and c2 once each", got)
	}

	if got := parents("t-i", "i3"); len(got["t-c"]) != 1 || got["t-c"][0] != "c1" {
		t.Errorf("parents of the deleted i3 = %v, want c1", got)
	}

	if got := parents("t-c", "c1"); len(got) != 0 {
		t.Errorf("a table nothing reads has parents %v", got)
	}

	mustExec(t, "DELETE FROM zz_roll_ic WHERE table_item_id = 'i1'")
	if got := parents("t-i", "i1"); len(got) != 0 {
		t.Errorf("parents of a row taken out of its link = %v, so they must be asked for before the change", got)
	}
}

func TestRollupParentsReadingLeaveOutRollupsOfOtherFields(t *testing.T) {
	w := setupRollups(t)
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at, formula)
		VALUES ('f9', 'ws', 't-c', 'billed', 'Billed', 'calculations', 3, 0,
		'{"type":"rollup","name":"ROLLUP","args":[{"type":"table","value":"t-i"},{"type":"link","value":"customer"},{"type":"source","value":"total"},{"type":"op","value":"SUM"}]}')`)

	reading := func(fields ...string) map[string][]string {
		t.Helper()
		got, err := w.GetRollupParentsReading(context.Background(), "t-i", []string{"i1", "i2", "i4"}, fields)
		if err != nil {
			t.Fatal(err)
		}

		return got
	}

	if got := reading("total"); len(got["t-c"]) != 2 {
		t.Errorf("parents reading total = %v, want c1 and c2", got)
	}

	if got := reading("name"); len(got) != 0 {
		t.Errorf("parents reading name = %v, want none", got)
	}

	if got := reading(); len(got) != 0 {
		t.Errorf("parents reading no field = %v, want none", got)
	}
}

func TestAJoinRollupListsOnlyTheLinkedRowsTheScopeKeeps(t *testing.T) {
	w := setupRollups(t)
	rollups := []model.RollupSpec{
		{TableID: "t-i", LinkField: "customer", SourceField: "name", Op: "JOIN"},
		{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "COUNTA"},
	}

	got, err := w.GetRollupValues(context.Background(), model.RollupQuery{
		TableID: "t-c", Rollups: rollups, RowIDs: []string{"c1"}, Scope: map[string]model.SQLFilter{"t-i": {SQL: "main.id IN (?)", Args: []any{"i2"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got[0].Values["c1"] != "invoice i2" || got[1].Values["c1"] != "1" {
		t.Errorf("join = %q, filled = %q; want only invoice i2 and 1", got[0].Values["c1"], got[1].Values["c1"])
	}
}

func TestAJoinRollupStopsAtItsLongestText(t *testing.T) {
	w := setupRollups(t)
	for i := range 200 {
		id := "long" + strconv.Itoa(i)
		mustExec(t, "INSERT INTO zz_roll_i (id, name, deleted_at) VALUES (?, ?, 0)", id, "a long invoice name "+id)
		mustExec(t, "INSERT INTO zz_roll_ic (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES (UUID(), 't-i', ?, 'l-ic', 'c3')", id)
	}

	got, err := w.GetRollupValues(context.Background(), model.RollupQuery{
		TableID: "t-c", Rollups: []model.RollupSpec{{TableID: "t-i", LinkField: "customer", SourceField: "name", Op: "JOIN"}}, RowIDs: []string{"c3"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if n := len([]rune(got[0].Values["c3"])); n == 0 || n > model.RollupJoinLength {
		t.Errorf("joined text is %d characters, want 1 to %d", n, model.RollupJoinLength)
	}
}

// rollupRows lists the rows of table, by id, that a filter on a rollup keeps,
// in the order of the rollup and then the id.
func rollupRows(t *testing.T, w *workspaceRepository, table, tableID string, spec model.RollupSpec, filter model.Filter, desc bool) []string {
	t.Helper()

	rollup, err := w.GetRollupSQL(context.Background(), tableID, spec, "")
	if err != nil {
		t.Fatal(err)
	}

	header := model.WorkspaceHeaders{Name: "r", Formula: &model.FormulaSpec{Type: model.FormulaRollup}, Rollup: &rollup}
	filter.Field = "r"
	where := w.BuildFilterSQLInline(model.FilterPayload{FlatFilters: []model.Filter{filter}}, []model.WorkspaceHeaders{header}, nil, nil)
	if where.SQL == "" {
		where.SQL = "1 = 1"
	}

	dir := "ASC"
	if desc {
		dir = "DESC"
	}

	rows, err := testDB.Query("SELECT main.id FROM "+table+" main WHERE "+where.SQL+" ORDER BY "+cmp.Or(rollup.Number, rollup.Expr)+" "+dir+", main.id", where.Args...)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}

		ids = append(ids, id)
	}

	return ids
}

func TestARollupSortsAndFiltersByTheValueShown(t *testing.T) {
	w := setupRollups(t)
	sum := model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "SUM"}
	max := model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "issued", Op: "MAX"}
	join := model.RollupSpec{TableID: "t-i", LinkField: "customer", SourceField: "name", Op: "JOIN"}
	lookup := model.RollupSpec{TableID: "t-c", LinkField: "customer", SourceField: "name", Op: "LOOKUP"}

	cases := []struct {
		name   string
		table  string
		spec   model.RollupSpec
		filter model.Filter
		desc   bool
		want   []string
	}{
		{"a sum of nothing is 0 and a deleted row counts for nothing", "zz_roll_c", sum, model.Filter{}, false, []string{"c2", "c3", "c1"}},
		{"sum descending", "zz_roll_c", sum, model.Filter{}, true, []string{"c1", "c2", "c3"}},
		{"is a number", "zz_roll_c", sum, model.Filter{Operator: "is", Value: "14.50"}, false, []string{"c1"}},
		{"is not keeps the rest", "zz_roll_c", sum, model.Filter{Operator: "is_not", Value: "14.5"}, false, []string{"c2", "c3"}},
		{"greater than", "zz_roll_c", sum, model.Filter{Operator: "greater_than", Value: "10"}, false, []string{"c1"}},
		{"at most", "zz_roll_c", sum, model.Filter{Operator: "less_or_equal", Value: "0"}, false, []string{"c2", "c3"}},
		{"a sum is always set", "zz_roll_c", sum, model.Filter{Operator: "is_not_set"}, false, nil},
		{"a max of nothing is not set", "zz_roll_c", max, model.Filter{Operator: "is_not_set"}, false, []string{"c3"}},
		{"a date max compares as text", "zz_roll_c", max, model.Filter{Operator: "greater_or_equal", Value: "2026-03-01"}, false, []string{"c1"}},
		{"join sorts by its text", "zz_roll_c", join, model.Filter{Operator: "is_set"}, true, []string{"c2", "c1"}},
		{"join is", "zz_roll_c", join, model.Filter{Operator: "is", Value: "invoice i1, invoice i2"}, false, []string{"c1"}},
		{"a lookup filters by the row picked", "zz_roll_i", lookup, model.Filter{Operator: "is", Value: "customer c1"}, false, []string{"i1", "i2", "i3"}},
		{"join contains", "zz_roll_c", join, model.Filter{Operator: "contains", Value: "i4"}, false, []string{"c2"}},
		{"join does not contain", "zz_roll_c", join, model.Filter{Operator: "not_contains", Value: "i4"}, false, []string{"c3", "c1"}},
		{"a lookup starts with", "zz_roll_i", lookup, model.Filter{Operator: "starts_with", Value: "customer c2"}, false, []string{"i4"}},
		{"between two numbers", "zz_roll_c", sum, model.Filter{Operator: "between", Value: "1", Value2: "14.5"}, false, []string{"c1"}},
		{"between takes both ends", "zz_roll_c", sum, model.Filter{Operator: "between", Value: "0", Value2: "14.5"}, false, []string{"c2", "c3", "c1"}},
		{"between two days on a date max", "zz_roll_c", max, model.Filter{Operator: "between", Value: "2026-01-01", Value2: "2026-03-01"}, false, []string{"c2"}},
		{"a lookup between two names", "zz_roll_i", lookup, model.Filter{Operator: "between", Value: "customer c2", Value2: "customer c9"}, false, []string{"i4"}},
		{"an unknown operator is left out", "zz_roll_c", sum, model.Filter{Operator: "nope", Value: "1"}, false, []string{"c2", "c3", "c1"}},
	}

	for _, c := range cases {
		tableID := "t-c"
		if c.table == "zz_roll_i" {
			tableID = "t-i"
		}

		if got := rollupRows(t, w, c.table, tableID, c.spec, c.filter, c.desc); !slices.Equal(got, c.want) {
			t.Errorf("%s: rows = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestARollupWithoutSQLIsNotFilteredBy(t *testing.T) {
	w := setupRollups(t)
	header := model.WorkspaceHeaders{Name: "r", Formula: &model.FormulaSpec{Type: model.FormulaRollup}}

	for _, rollup := range []*model.RollupSQL{nil, {}} {
		header.Rollup = rollup
		filter := w.BuildFilterSQLInline(model.FilterPayload{FlatFilters: []model.Filter{{Field: "r", Operator: "is", Value: "1"}}}, []model.WorkspaceHeaders{header}, nil, nil)
		if filter.SQL != "" {
			t.Errorf("rollup %+v filtered by %q, want no condition", rollup, filter.SQL)
		}
	}

	gone, err := w.GetRollupSQL(context.Background(), "t-c", model.RollupSpec{TableID: "t-i", LinkField: "nope", Op: "COUNT"}, "")
	if err != nil || gone.Expr != "" {
		t.Errorf("a rollup over a missing link = %+v, %v; want no SQL", gone, err)
	}
}

func TestARollupOfADeletedFieldGivesNothing(t *testing.T) {
	w := setupRollups(t)
	mustExec(t, "UPDATE workspace_fields SET deleted_at = 1 WHERE id = 'f1'")

	all, err := w.GetRollupValues(context.Background(), model.RollupQuery{
		TableID: "t-c", Rollups: []model.RollupSpec{{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "SUM"}}, RowIDs: []string{"c1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, has := all[0].Values["c1"]; has && got != "" {
		t.Errorf("sum over the deleted total = %q, want none", got)
	}
}

func TestALookupOfSeveralNumbersHasNoNumberToSortOrFilterBy(t *testing.T) {
	w := setupRollups(t)
	mustExec(t, "ALTER TABLE zz_roll_c ADD COLUMN score VARCHAR(50)")
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at)
		VALUES ('f3', 'ws', 't-c', 'score', 'Score', 'number', 3, 0)`)
	mustExec(t, "UPDATE zz_roll_c SET score = CASE id WHEN 'c1' THEN '10.50' WHEN 'c2' THEN '4' ELSE '7' END")
	mustExec(t, "INSERT INTO zz_roll_ic (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES (UUID(), 't-i', 'i1', 'l-ic', 'c2')")
	lookup := model.RollupSpec{TableID: "t-c", LinkField: "customer", SourceField: "score", Op: "LOOKUP"}

	if got := rollupRows(t, w, "zz_roll_i", "t-i", lookup, model.Filter{Operator: "greater_than", Value: "5"}, false); !slices.Equal(got, []string{"i2", "i3"}) {
		t.Errorf("greater than 5: rows = %v, want i2 and i3, as i1 shows 10.50, 4 and no one number", got)
	}

	if got := rollupRows(t, w, "zz_roll_i", "t-i", lookup, model.Filter{}, false); !slices.Equal(got, []string{"i1", "i4", "i2", "i3"}) {
		t.Errorf("sorted: rows = %v, want i1 with no number first, then i4 at 4, then i2 and i3 at 10.50", got)
	}
}
