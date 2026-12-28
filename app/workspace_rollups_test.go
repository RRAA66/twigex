// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type rollupStore struct {
	fakeDocumentStore
	asked int
	last  model.RollupQuery
}

func (s *rollupStore) IsTableSingleSelect(string) (bool, error) { return false, nil }

func (s *rollupStore) GetRollupValues(_ context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	s.asked++
	s.last = q
	out := make([]model.RollupValues, len(q.Rollups))
	for i, r := range q.Rollups {
		switch r.Op {
		case "COUNT":
			out[i] = model.RollupValues{Values: map[string]string{"c1": "2"}, Numeric: true}
		case "MAX":
			out[i] = model.RollupValues{Values: map[string]string{"c1": "2026-05-01"}}
		default:
			out[i] = model.RollupValues{Values: map[string]string{"c1": "14.5", "c2": "3.456"}, Numeric: true}
		}
	}

	return out, nil
}

func (s *rollupStore) GetRollupSQL(_ context.Context, _ string, spec model.RollupSpec, scope string) (model.RollupSQL, error) {
	s.asked++

	if scope != "" {
		scope = " within " + scope
	}

	return model.RollupSQL{Expr: "text_" + spec.Op + scope, Number: "number_" + spec.Op + scope}, nil
}

func rollupFormula(op string) *model.FormulaSpec {
	return &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: "t-i"}, {Type: "link", Value: "customer"}, {Type: "source", Value: "total"}, {Type: "op", Value: op},
	}}
}

func rollupFixture() (*App, *rollupStore, []model.WorkspaceHeaders) {
	s := &rollupStore{fakeDocumentStore: fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"billed":   {FieldType: "calculations", Formula: rollupFormula("SUM")},
			"invoices": {FieldType: "calculations", Formula: rollupFormula("COUNT")},
			"last":     {FieldType: "calculations", Formula: rollupFormula("MAX")},
			"twice":    {FieldType: "calculations", Formula: expression("[billed] * 2")},
		},
	}}}
	a := &App{}
	a.Store.Workspace = s

	headers := []model.WorkspaceHeaders{
		{Name: "billed", HeaderUsage: "calculations"},
		{Name: "invoices", HeaderUsage: "calculations"},
		{Name: "last", HeaderUsage: "calculations"},
		{Name: "twice", HeaderUsage: "calculations"},
	}

	return a, s, headers
}

func TestRowsCarryTheRollupsOfTheirLinkedRowsAndCalculationsMayReadThem(t *testing.T) {
	a, s, headers := rollupFixture()
	rows := []map[string]any{{"id": "c1", "billed": "stale"}, {"id": "c2"}, {"id": "c3"}}

	a.withCalculatedValues(withEveryRollupRow(context.Background()), "t-c", headers, rows)

	want := []map[string]any{
		{"billed": "14.5", "invoices": "2", "last": "2026-05-01", "twice": "29"},
		{"billed": "3.46", "invoices": "0", "last": "", "twice": "6.92"},
		{"billed": "0", "invoices": "0", "last": "", "twice": "0"},
	}

	for i, w := range want {
		for name, v := range w {
			if rows[i][name] != v {
				t.Errorf("row %d %s = %v, want %v", i, name, rows[i][name], v)
			}
		}
	}

	if s.asked != 1 {
		t.Errorf("the store was asked %d times, want once for all the rollups", s.asked)
	}
}

type rollupAccess struct {
	openAccess
	scopes     []model.RowScope
	hidden     map[string]string
	unreadable bool
}

func (r rollupAccess) RowScopes(string) []model.RowScope { return r.scopes }

func (r rollupAccess) RestrictedFields(string) map[string]string { return r.hidden }

func (r rollupAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	if r.unreadable {
		return nil
	}

	return tables
}

func rollupRowsFor(access interfaces.WorkspaceAccess) (map[string]any, *rollupStore) {
	a, s, headers := rollupFixture()
	rows := []map[string]any{{"id": "c1"}}
	ctx := context.Background()
	if access != nil {
		ctx = withRollupAccess(ctx, access, "anna")
	}

	a.withCalculatedValues(ctx, "t-c", headers, rows)

	return rows[0], s
}

func TestARollupCountsOnlyTheLinkedRowsTheViewerMaySee(t *testing.T) {
	_, s := rollupRowsFor(rollupAccess{scopes: []model.RowScope{{OwnerColumn: "created_by"}}})
	scope := s.last.Scope["t-i"]
	if scope.SQL != "`created_by` = ?" || len(scope.Args) != 1 || scope.Args[0] != "anna" {
		t.Errorf("scope = %+v, want the rows the viewer created", scope)
	}

	_, s = rollupRowsFor(rollupAccess{})
	if scope := s.last.Scope["t-i"]; scope.SQL != "" {
		t.Errorf("a viewer who sees every row got the scope %q", scope.SQL)
	}

	_, s = rollupRowsFor(nil)
	if s.asked != 0 {
		t.Error("a path with no viewer read the linked rows")
	}
}

// A rollup shows its value even when it reads a field or a table the viewer's
// roles hide, and is empty only on a path that names no viewer.
func TestARollupIsEmptyOnlyWithoutAViewer(t *testing.T) {
	for name, access := range map[string]rollupAccess{
		"hidden field":     {hidden: map[string]string{"total": model.FieldAccessHidden}},
		"unreadable table": {unreadable: true},
	} {
		row, _ := rollupRowsFor(access)
		if fmt.Sprint(row["billed"], " ", row["last"], " ", row["invoices"]) != "14.5 2026-05-01 2" {
			t.Errorf("%s: billed = %v, last = %v, invoices = %v, want 14.5, 2026-05-01 and 2", name, row["billed"], row["last"], row["invoices"])
		}
	}

	row, s := rollupRowsFor(nil)
	if row["billed"] != "" || row["last"] != "" || s.asked != 0 {
		t.Errorf("no viewer: billed = %v, last = %v, read %d times; want both empty and nothing read", row["billed"], row["last"], s.asked)
	}
}

func TestARollupsViewDiffersOnlyForAViewerWithLessThanEveryRow(t *testing.T) {
	a, _, _ := rollupFixture()
	spec, _ := rollupFormula("SUM").Rollup()
	rollups := []tableRollup{{name: "billed", spec: spec}}

	cases := []struct {
		name   string
		access rollupAccess
		differ bool
	}{
		{"sees every row", rollupAccess{}, false},
		{"row limit", rollupAccess{scopes: []model.RowScope{{OwnerColumn: "created_by"}}}, true},
		{"hidden source field", rollupAccess{hidden: map[string]string{"total": model.FieldAccessHidden}}, false},
		{"unreadable table", rollupAccess{unreadable: true}, false},
	}

	for _, c := range cases {
		if got := a.rollupsDiffer(context.Background(), c.access, "anna", rollups); got != c.differ {
			t.Errorf("%s: differs = %v, want %v", c.name, got, c.differ)
		}
	}
}

func TestAFooterTotalsARollupOverEveryRowInBatches(t *testing.T) {
	a, s, headers := rollupFixture()
	q := &gridQuery{headers: headers, isColumn: func(string) bool { return true }}
	engine := a.tableCalculationsOf(withEveryRollupRow(context.Background()), "t-c")
	cols, columns, dates := footerColumns(q, engine)

	if !slices.Contains(columns, "id") {
		t.Fatalf("columns %v lack id, which the rollups are read by", columns)
	}

	stream := func(fn func(map[string]any) error) error {
		for i := 0; i < 2500; i++ {
			id := "c3"
			if i%2 == 0 {
				id = "c1"
			}

			if err := fn(map[string]any{"id": id}); err != nil {
				return err
			}
		}

		return nil
	}

	totals, err := footerTotals(stream, cols, engine, dates)
	if err != nil {
		t.Fatal(err)
	}

	if totals["billed"] != 1250*14.5 || totals["invoices"] != 2500.0 || totals["last"] != "" {
		t.Errorf("totals = %v, want billed 18125, invoices 2500 (a sum of counts) and no total for dates", totals)
	}

	if s.asked != 3 {
		t.Errorf("the store was asked %d times, want once for each of 3 batches", s.asked)
	}
}

func TestARollupFormulaMustNameWhatItReads(t *testing.T) {
	cases := map[string]struct {
		f  *model.FormulaSpec
		ok bool
	}{
		"sum":            {rollupFormula("SUM"), true},
		"count no field": {&model.FormulaSpec{Type: "rollup", Name: "ROLLUP", Args: []model.FormulaArg{{Type: "table", Value: "t"}, {Type: "link", Value: "l"}, {Type: "op", Value: "COUNT"}}}, true},
		"sum no field":   {&model.FormulaSpec{Type: "rollup", Name: "ROLLUP", Args: []model.FormulaArg{{Type: "table", Value: "t"}, {Type: "link", Value: "l"}, {Type: "op", Value: "SUM"}}}, false},
		"unknown op":     {rollupFormula("MEDIAN"), false},
		"no args":        {&model.FormulaSpec{Type: "rollup", Name: "ROLLUP"}, false},
	}

	for name, c := range cases {
		if c.f.IsValid() != c.ok {
			t.Errorf("%s: IsValid = %v, want %v", name, c.f.IsValid(), c.ok)
		}
	}
}

// fakeRollupRowStore gives a row whose table has one rollup, and answers it
// with the total of the rows the scope lets through.
type fakeRollupRowStore struct {
	fakeTaskRowStore
	meta *model.TableHeaderMeta
}

func (f fakeRollupRowStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return f.meta, nil
}

func (f fakeRollupRowStore) GetRollupParents(_ context.Context, tableID string, _ []string) (map[string][]string, error) {
	if tableID == "t-i" {
		return map[string][]string{"t-c": {"row-1"}}, nil
	}

	return nil, nil
}

func (f fakeRollupRowStore) GetTableName(tableID string) (string, error) {
	return "tbl_" + tableID, nil
}

func (f fakeRollupRowStore) IsTableSingleSelect(string) (bool, error) { return false, nil }

func (f fakeRollupRowStore) GetRollupValues(_ context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	total := "100"
	if q.Scope["t-i"].SQL != "" {
		total = "40"
	}

	return []model.RollupValues{{Values: map[string]string{"row-1": total}, Numeric: true}}, nil
}

func TestAChangeCarriesEachUsersOwnRollup(t *testing.T) {
	roles := changeRoles{limits: map[string]map[string][]string{"assigned": {"t-i": {"i1"}}}}
	a, clients := changeApp([]string{"member", "assigned"}, roles)
	ws := a.Store.Workspace.(perUserRoleStore)
	a.Store.Workspace = fakeRollupRowStore{
		fakeTaskRowStore: fakeTaskRowStore{perUserRoleStore: ws},
		meta: &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
			"billed": {FieldType: "calculations", Formula: rollupFormula("SUM")},
			"twice":  {FieldType: "calculations", Formula: expression("[billed] * 2")},
			"more":   {FieldType: "calculations", Formula: expression("[twice] + 1")},
			"plain":  {FieldType: "calculations", Formula: expression("1 + 1")},
		}},
	}
	a.publishProjectChange(context.Background(), projectChange{
		kind: "task_updated", workspaceID: "ws-a", tableID: "t-c",
		task:    map[string]interface{}{"id": "row-1", "billed": "100", "twice": "200", "more": "201", "plain": "x"},
		headers: []model.WorkspaceHeaders{{Name: "billed", HeaderUsage: "calculations"}},
	})

	for user, want := range map[string]string{"member": "100", "assigned": "40"} {
		row, _ := received(clients[user])["task"].(map[string]any)
		if row["billed"] != want {
			t.Errorf("%s sees billed = %v, want %s", user, row["billed"], want)
		}

		_, hasTwice := row["twice"]
		_, hasMore := row["more"]
		if hasTwice != (user == "member") || hasMore != hasTwice || row["plain"] != "x" {
			t.Errorf("%s: twice present = %v, plain = %v; a calculation over the rollup must not carry the full total to a restricted viewer", user, hasTwice, row["plain"])
		}
	}
}

func TestCalculationsOverARollupAreFoundThroughOtherCalculations(t *testing.T) {
	a, _, _ := rollupFixture()
	engine := a.tableCalculationsOf(withEveryRollupRow(context.Background()), "t-c")

	if got := engine.fromRollups(); len(got) != 1 || got[0] != "twice" {
		t.Errorf("fromRollups = %v, want [twice]", got)
	}
}

func TestAChangeToALinkedRowSendsTheRowsWhoseRollupsReadIt(t *testing.T) {
	a, clients := changeApp([]string{"member"}, changeRoles{})
	ws := a.Store.Workspace.(perUserRoleStore)
	a.Store.Workspace = fakeRollupRowStore{
		fakeTaskRowStore: fakeTaskRowStore{perUserRoleStore: ws, rows: map[string]map[string]interface{}{
			"inv-1": {"id": "inv-1", "name": "Invoice"}, "row-1": {"id": "row-1", "name": "Customer"},
		}},
		meta: &model.TableHeaderMeta{},
	}
	a.publishTaskRow(context.Background(), "task_updated", "ws-a", "t-i", "inv-1")

	var got []string
	for data := received(clients["member"]); data != nil; data = received(clients["member"]) {
		row, _ := data["task"].(map[string]any)
		got = append(got, fmt.Sprint(data["table_id"], "/", row["id"]))
	}

	if !slices.Equal(got, []string{"t-i/inv-1", "t-c/row-1"}) {
		t.Errorf("sent %v, want the invoice and then the customer whose rollups read it", got)
	}
}

// A rollup whose rows a row rule limits is sorted and filtered by what the
// viewer's own rows give, and one that reads a field or a table the viewer's
// roles hide by what every row gives.
func TestARollupIsSortedAndFilteredByWhatItsViewersRowsGive(t *testing.T) {
	cases := []struct {
		name   string
		access rollupAccess
		want   map[string]string
	}{
		{"sees every row", rollupAccess{}, map[string]string{"billed": "number_SUM", "invoices": "number_COUNT"}},
		{"row limit", rollupAccess{scopes: []model.RowScope{{OwnerColumn: "created_by"}}}, map[string]string{
			"billed": "number_SUM within `created_by` = 'anna'", "invoices": "number_COUNT within `created_by` = 'anna'",
		}},
		{"hidden source field", rollupAccess{hidden: map[string]string{"total": model.FieldAccessHidden}}, map[string]string{"billed": "number_SUM", "invoices": "number_COUNT"}},
		{"unreadable table", rollupAccess{unreadable: true}, map[string]string{"billed": "number_SUM", "invoices": "number_COUNT"}},
	}

	for _, c := range cases {
		a, _, _ := rollupFixture()
		headers := []model.WorkspaceHeaders{
			{Name: "billed", HeaderUsage: "calculations", Formula: rollupFormula("SUM")},
			{Name: "invoices", HeaderUsage: "calculations", Formula: rollupFormula("COUNT")},
			{Name: "twice", HeaderUsage: "calculations", Formula: expression("[billed] * 2")},
		}

		viewer := &rollupViewer{userID: "anna", load: func() interfaces.WorkspaceAccess { return c.access }}
		used := model.FilterPayload{Sort: []model.SortParam{{Field: "billed"}}, FlatFilters: []model.Filter{{Field: "invoices", Operator: "is_set"}}}
		a.withRollupSQL(context.Background(), viewer, "t-c", headers, used)

		order := rollupOrder(headers)
		if len(order) != 2 || order["billed"] != c.want["billed"] || order["invoices"] != c.want["invoices"] {
			t.Errorf("%s: order = %v, want %v", c.name, order, c.want)
		}
	}
}

func TestAScopeIsWrittenIntoARollupOnlyWhenItsArgumentsAreSafe(t *testing.T) {
	for _, c := range []struct {
		scope model.SQLFilter
		want  string
		ok    bool
	}{
		{model.SQLFilter{}, "", true},
		{model.SQLFilter{SQL: "main.id IN (?,?)", Args: []any{"a1-b2", "Order 1"}}, "main.id IN ('a1-b2','Order 1')", true},
		{model.SQLFilter{SQL: "main.name = ?", Args: []any{"it's"}}, "", false},
		{model.SQLFilter{SQL: "main.name = ?", Args: []any{`a\`}}, "", false},
		{model.SQLFilter{SQL: "main.n = ?", Args: []any{5}}, "", false},
		{model.SQLFilter{SQL: "main.n = ? AND ?", Args: []any{"a"}}, "", false},
	} {
		got, ok := inlineScope(c.scope)
		if got != c.want || ok != c.ok {
			t.Errorf("inlineScope(%v) = %q, %v; want %q, %v", c.scope, got, ok, c.want, c.ok)
		}
	}
}

func TestAGridSortsByARollupOrLeavesItOut(t *testing.T) {
	known := func(string) bool { return true }
	sort := []model.SortParam{{Field: "billed", Direction: "desc"}, {Field: "name"}}

	got := buildSortSQL(sort, known, nil, nil, map[string]string{"billed": "(SELECT 1)"})
	if want := "ORDER BY (SELECT 1) DESC, main.`name` ASC, main.id ASC"; got != want {
		t.Errorf("sort = %q, want %q", got, want)
	}

	got = buildSortSQL(sort, known, nil, nil, map[string]string{"billed": ""})
	if want := "ORDER BY main.`name` ASC, main.id ASC"; got != want {
		t.Errorf("sort by a rollup the user may not use = %q, want %q", got, want)
	}
}

func TestARollupNoSortOrFilterNamesIsNotWorkedOut(t *testing.T) {
	a, s, _ := rollupFixture()
	headers := []model.WorkspaceHeaders{{Name: "billed", HeaderUsage: "calculations", Formula: rollupFormula("SUM")}}
	viewer := &rollupViewer{userID: "anna", load: func() interfaces.WorkspaceAccess { return rollupAccess{} }}

	a.withRollupSQL(context.Background(), viewer, "t-c", headers, model.FilterPayload{Sort: []model.SortParam{{Field: "name"}}})

	if s.asked != 0 || headers[0].Rollup != nil {
		t.Errorf("a rollup nothing sorts or filters by was worked out: asked %d, %+v", s.asked, headers[0].Rollup)
	}
}

// deepRollupStore is a Customers table whose spend sums the total of its
// orders, and an Orders table whose total sums the amount of its lines. Each
// clerk created lines of their own, and every member holds the role clerk.
type deepRollupStore struct {
	fakeTaskRowStore
}

func deepRollup(table, source string) *model.FormulaSpec {
	return &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: table}, {Type: "link", Value: "link"}, {Type: "source", Value: source}, {Type: "op", Value: "SUM"},
	}}
}

func (deepRollupStore) GetTableHeaderMeta(_ context.Context, tableID string) (*model.TableHeaderMeta, error) {
	switch tableID {
	case "t-c":
		return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
			"spend": {FieldType: "calculations", Formula: deepRollup("t-o", "total")},
		}}, nil
	case "t-o":
		return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
			"total":  {FieldType: "calculations", Formula: deepRollup("t-l", "amount")},
			"amount": {FieldType: "number"},
		}}, nil
	}

	return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{"amount": {FieldType: "number"}}}, nil
}

func (deepRollupStore) GetRoleNamesForUsers(_ context.Context, _ string, userIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(userIDs))
	for _, id := range userIDs {
		out[id] = []string{"role-clerk"}
	}

	return out, nil
}

func (deepRollupStore) GetTableName(tableID string) (string, error) { return "tbl_" + tableID, nil }

func (deepRollupStore) IsTableSingleSelect(string) (bool, error) { return false, nil }

func (deepRollupStore) GetRollupRows(context.Context, model.RollupQuery) (map[string][]string, error) {
	return map[string][]string{"row-1": {"o1", "o2"}}, nil
}

func (deepRollupStore) GetTasksByIDs(_ context.Context, _ string, ids []string, _ model.SQLFilter) ([]map[string]interface{}, error) {
	rows := make([]map[string]interface{}, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, map[string]interface{}{"id": id})
	}

	return rows, nil
}

// GetRollupValues gives each order the total of the lines the scope lets
// through: clerk-a's, clerk-b's or every line.
func (deepRollupStore) GetRollupValues(_ context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	if q.TableID == "t-c" {
		return []model.RollupValues{{Values: map[string]string{"row-1": "100"}, Numeric: true}}, nil
	}

	totals := map[string]string{"o1": "50", "o2": "50"}
	if scope := q.Scope["t-l"]; len(scope.Args) == 1 {
		switch scope.Args[0] {
		case "clerk-a":
			totals = map[string]string{"o1": "10", "o2": "1"}
		case "clerk-b":
			totals = map[string]string{"o1": "20", "o2": "2"}
		}
	}

	return []model.RollupValues{{Values: totals, Numeric: true}}, nil
}

type deepRollupRoles map[string][]model.RowScope

func (r deepRollupRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess {
	return deepRollupAccess{scopes: r}
}

type deepRollupAccess struct {
	openAccess
	scopes map[string][]model.RowScope
}

func (d deepRollupAccess) RowScopes(tableID string) []model.RowScope { return d.scopes[tableID] }

func (deepRollupAccess) RestrictedFields(string) map[string]string { return nil }

func (deepRollupAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	return tables
}

func publishDeepRollup(t *testing.T, scopes deepRollupRoles, clerks ...string) map[string]string {
	t.Helper()
	a, clients := changeApp(clerks, changeRoles{})
	ws := a.Store.Workspace.(perUserRoleStore)
	users := a.Store.User.(fakeChangeUserStore).users
	for _, id := range clerks {
		ws.members[id] = true
		users[id] = model.User{ID: id, Role: model.SystemUserRoleId}
	}

	a.WorkspaceRoles = scopes
	a.Store.Workspace = deepRollupStore{fakeTaskRowStore{
		perUserRoleStore: ws,
		rows:             map[string]map[string]interface{}{"row-1": {"id": "row-1"}},
	}}
	a.publishProjectChange(context.Background(), projectChange{
		kind: "task_updated", workspaceID: "ws-a", tableID: "t-c",
		task:    map[string]interface{}{"id": "row-1", "spend": "100"},
		headers: []model.WorkspaceHeaders{{Name: "spend", HeaderUsage: "calculations"}},
	})

	spend := map[string]string{}
	for _, id := range clerks {
		row, _ := received(clients[id])["task"].(map[string]any)
		spend[id] = fmt.Sprint(row["spend"])
	}

	return spend
}

// A clerk whose row rule limits only the lines that the orders' totals read
// gets the spend over their own lines, as their grid shows it, not over
// every line.
func TestAChangeCarriesARollupOverRowsADeeperRowRuleLimits(t *testing.T) {
	own := deepRollupRoles{"t-l": {{OwnerColumn: "created_by"}}}

	if got := publishDeepRollup(t, own, "clerk-a")["clerk-a"]; got != "11" {
		t.Errorf("clerk-a sees spend = %s, want 11 from their own lines", got)
	}
}

// Two clerks share a role and a row rule on the orders that names no user,
// but each sees only their own lines: neither gets the other's copy.
func TestMembersWithTheSameRolesShareACopyOnlyWhenTheirDeeperRowsMatch(t *testing.T) {
	scopes := deepRollupRoles{
		"t-o": {{RecordLimits: map[string][]string{"t-o": {"o1", "o2"}}}},
		"t-l": {{OwnerColumn: "created_by"}},
	}

	got := publishDeepRollup(t, scopes, "clerk-a", "clerk-b")
	if got["clerk-a"] != "11" || got["clerk-b"] != "22" {
		t.Errorf("spend = %v, want clerk-a 11 and clerk-b 22 from their own lines", got)
	}
}
