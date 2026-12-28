// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

// salesApp is an invoice form with a repeating section of its lines.
func salesApp() *model.WorkspaceApp {
	return &model.WorkspaceApp{
		Name: "Sales",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-inv", Name: "Invoice", TableID: "t-inv", SectionType: "form",
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "number"}, {HeaderName: "net"}},
			},
			{
				ID: "sec-items", Name: "Items", TableID: "t-items", SectionType: "repeating",
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "invoice", FieldType: "link", ParentTableID: "t-inv"},
					{HeaderName: "product", FieldType: "link", ParentTableID: "t-prod"},
					{HeaderName: "rate"},
					{HeaderName: "qty"},
				},
			},
		},
	}
}

func markedRules() []model.WorkspaceTableRules {
	return []model.WorkspaceTableRules{
		{
			TableID: "t-items", LinesOfTableID: "t-inv", LinesLinkField: "invoice",
			Rules: model.TableRules{FetchFrom: []model.TableFetchRule{{Field: "rate", LinkField: "product", Col: "list_price"}}},
		},
		{
			TableID: "t-inv",
			Rules: model.TableRules{
				AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "INV-", Padding: 4},
				Totals:     []model.TableTotalRule{{TargetField: "grand", LinesTableID: "t-items", SourceField: "amount", Op: "MAX"}},
				NameFrom:   &model.TableNameFrom{Field: "number"},
			},
		},
	}
}

func TestAMarkedTableGivesTheAppItsRules(t *testing.T) {
	app := salesApp()
	app.TableRules = markedRules()

	applyTableRules(app)

	inv, items := app.Sections[0], app.Sections[1]
	if items.LinesOfTableID != "t-inv" || items.LinesLinkField != "invoice" {
		t.Fatalf("items %+v, want the lines of invoices", items)
	}

	if inv.NameFillSectionID != "sec-inv" || inv.NameFillField != "number" || items.NameFillField != "" {
		t.Errorf("names from %s.%s and %q, want the invoice named after its number", inv.NameFillSectionID, inv.NameFillField, items.NameFillField)
	}

	if !inv.AutoNumberEnabled || inv.AutoNumberPrefix != "INV-" || inv.AutoNumberPadding != 4 {
		t.Errorf("numbering %v %q %d, want the table's INV- with 4 digits", inv.AutoNumberEnabled, inv.AutoNumberPrefix, inv.AutoNumberPadding)
	}

	want := []model.AggregationRule{{TargetField: "grand", SourceSectionID: "sec-items", SourceField: "amount", Op: "MAX"}}
	if !slices.Equal(inv.AggregationRules, want) {
		t.Errorf("totals %v, want %v", inv.AggregationRules, want)
	}

	if f := items.Fields[2]; f.FetchFromField != "product" || f.FetchFromCol != "list_price" {
		t.Errorf("rate fetches %s.%s, want product.list_price", f.FetchFromField, f.FetchFromCol)
	}

	if f := items.Fields[3]; f.FetchFromField != "" {
		t.Errorf("qty still fetches %s.%s, which the table does not", f.FetchFromField, f.FetchFromCol)
	}
}

func TestATableWithoutLinesGivesItsSectionsItsRulesButNoTotals(t *testing.T) {
	app := salesApp()
	app.TableRules = []model.WorkspaceTableRules{
		{TableID: "t-inv", Rules: model.TableRules{
			AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "X-", Padding: 3},
			Totals:     []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-items", SourceField: "amount", Op: "SUM"}},
		}},
		{TableID: "t-items", Rules: model.TableRules{FetchFrom: []model.TableFetchRule{{Field: "qty", LinkField: "product", Col: "pack"}}}},
	}

	applyTableRules(app)

	inv, items := app.Sections[0], app.Sections[1]
	if !inv.AutoNumberEnabled || inv.AutoNumberPrefix != "X-" || len(inv.AggregationRules) != 0 {
		t.Errorf("invoice %+v, want the table's numbering and no totals over rows that are not its lines", inv)
	}

	if f := items.Fields[3]; f.FetchFromField != "product" || f.FetchFromCol != "pack" || items.LinesOfTableID != "" {
		t.Errorf("items %+v, want qty fetched by the table's rule", items)
	}
}

func TestLinesGetTheirParentsRowWithTwoFormSections(t *testing.T) {
	app := salesApp()
	app.TableRules = markedRules()
	applyTableRules(app)
	app.Sections = append(app.Sections, model.WorkspaceAppSection{ID: "sec-client", TableID: "t-client", SectionType: "form"})

	sections := map[string]*appSubmitSection{}
	for _, s := range app.Sections {
		sections[s.ID] = newAppSubmitSection(s, nil, nil)
	}

	submitted := []model.AppSectionSubmit{{SectionID: "sec-client"}, {SectionID: "sec-inv"}, {SectionID: "sec-items"}}
	parentTables := appParentTables(submitted, sections)
	markLinesParents(submitted, sections)

	if !sections["sec-items"].fillsParentLink("invoice", parentTables) || sections["sec-items"].fillsParentLink("product", parentTables) {
		t.Errorf("the lines' invoice link is not filled in, or another link is")
	}
}

func TestAConversionPlacesWhatItCanAndListsWhatItCannot(t *testing.T) {
	snap := &model.LinesSnapshot{
		Lines: []model.LineRow{
			{ID: "l1", Values: map[string]string{"amount": "10"}},
			{ID: "l2", Values: map[string]string{"amount": "5.5"}},
			{ID: "l3", Values: map[string]string{"amount": "1"}},
			{ID: "l4", Values: map[string]string{"amount": "2"}},
			{ID: "l5", Values: map[string]string{"amount": "4"}},
		},
		Parents: map[string]model.LineRow{
			"p1": {ID: "p1", Name: "INV-1", Values: map[string]string{"net": "10.00"}},
			"p2": {ID: "p2", Name: "INV-2", Values: map[string]string{"net": "4.00"}},
		},
		Linked:    map[string][]string{"l1": {"p1"}, "l3": {"p1", "p2"}, "l5": {"p2"}},
		Submitted: map[string][]string{"l2": {"p1"}},
		Positions: map[string]model.LinePosition{"l5": {RowID: "l5", ParentID: "p2", Position: 7}},
	}

	preview := &model.LinesConvertPreview{}
	write := &model.LinesConversionWrite{Query: model.LinesQuery{TableID: "t-items"}, NewLinks: map[string]string{}, Totals: map[string]map[string]string{}}
	placed := placeLines(snap, preview, write)
	sumLines(snap, placed, []model.TableTotalRule{{TargetField: "net", SourceField: "amount", Op: "SUM"}}, func(f string) string { return f }, preview, write)

	if preview.Placed != 3 || preview.NoParentCount != 1 || preview.TwoParentsCount != 1 || preview.NoParent[0].ID != "l4" || preview.TwoParents[0].ID != "l3" {
		t.Errorf("preview %+v, want 3 placed, l4 without a parent and l3 with two", preview)
	}

	want := []model.LinePosition{{RowID: "l1", TableID: "t-items", ParentID: "p1", Position: 1}, {RowID: "l2", TableID: "t-items", ParentID: "p1", Position: 2}}
	if !slices.Equal(write.Positions, want) {
		t.Errorf("positions %v, want %v", write.Positions, want)
	}

	if len(write.NewLinks) != 1 || write.NewLinks["l2"] != "p1" {
		t.Errorf("new links %v, want l2 linked to p1 from its submission", write.NewLinks)
	}

	if len(write.Totals) != 1 || write.Totals["p1"]["net"] != "15.5" || preview.ChangedTotalsCount != 1 || preview.ChangedTotals[0].New != "15.50" {
		t.Errorf("totals %v, changes %+v; want only p1's net to change to 15.5", write.Totals, preview.ChangedTotals)
	}
}

// fakeLinesStore holds an invoice table and its items for a conversion.
type fakeLinesStore struct {
	*fakeAppExportStore
	rules     map[string]model.WorkspaceTableRules
	applied   []model.LinesConversionWrite
	applyTime time.Duration
}

func (f *fakeLinesStore) SaveTableRules(_ context.Context, r model.WorkspaceTableRules) error {
	f.rules[r.TableID] = r
	return nil
}

func (f *fakeLinesStore) SaveTableRuleSet(_ context.Context, r model.WorkspaceTableRules) error {
	saved := f.rules[r.TableID]
	saved.TableID, saved.WorkspaceID, saved.Rules = r.TableID, r.WorkspaceID, r.Rules
	f.rules[r.TableID] = saved

	return nil
}

func (f *fakeLinesStore) GetAppLinePairs(context.Context, string) ([]model.AppLinePair, error) {
	return []model.AppLinePair{
		{AppID: "a1", WorkspaceID: "ws", TableID: "t-items", ParentTableID: "t-inv"},
		{AppID: "a3", WorkspaceID: "ws", TableID: "t-orders", ParentTableID: "t-customers", FilledAsForm: true},
	}, nil
}

func (f *fakeLinesStore) GetTableRules(_ context.Context, ids []string) ([]model.WorkspaceTableRules, error) {
	var all []model.WorkspaceTableRules
	for _, r := range f.rules {
		if slices.Contains(ids, r.TableID) || slices.Contains(ids, r.LinesOfTableID) {
			all = append(all, r)
		}
	}

	return all, nil
}

func (f *fakeLinesStore) GetTableHeaderMeta(_ context.Context, tableID string) (*model.TableHeaderMeta, error) {
	parent := map[string]string{"t-items": "t-inv", "t-orders": "t-customers"}[tableID]
	if parent == "" {
		return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{"net": {}, "number": {}}}, nil
	}

	return &model.TableHeaderMeta{
		Fields:       map[string]model.WorkspaceFieldData{"invoice": {DisplayName: "Invoice"}, "amount": {}},
		Links:        map[string]string{"invoice": "l-" + tableID},
		LinkedTables: map[string]model.LinkedTableMeta{"l-" + tableID: {ParentTableID: parent}},
	}, nil
}

func (f *fakeLinesStore) GetTableName(tableID string) (string, error) { return "zz_" + tableID, nil }

func (f *fakeLinesStore) GetTableFieldsForApp(context.Context, string, string) ([]model.TableFieldInfo, error) {
	return nil, nil
}

func (f *fakeLinesStore) ReadLinesSnapshot(context.Context, model.LinesQuery) (*model.LinesSnapshot, error) {
	return &model.LinesSnapshot{
		Lines:   []model.LineRow{{ID: "l1", Values: map[string]string{"amount": "7"}}},
		Parents: map[string]model.LineRow{"p1": {ID: "p1", Values: map[string]string{}}},
		Linked:  map[string][]string{"l1": {"p1"}},
	}, nil
}

func (f *fakeLinesStore) ApplyLinesConversion(ctx context.Context, c model.LinesConversionWrite) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	if deadline, ok := ctx.Deadline(); ok {
		f.applyTime = time.Until(deadline)
	}

	f.applied = append(f.applied, c)
	for _, r := range c.Rules {
		f.rules[r.TableID] = r
	}

	return nil
}

func (f *fakeLinesStore) EnsureAutoNumberIndex(context.Context, string, string) error { return nil }

func TestASavedAppsLinesAreConvertedOnceAndNotAgainOnceUnmarked(t *testing.T) {
	ws := &fakeLinesStore{fakeAppExportStore: &fakeAppExportStore{}, rules: map[string]model.WorkspaceTableRules{}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws

	for range 2 {
		if err := a.convertAppLines(context.Background(), "", nil); err != nil {
			t.Fatalf("convertAppLines: %v", err)
		}
	}

	if len(ws.applied) != 1 {
		t.Fatalf("converted %d times, want once and not the orders an app fills as a form", len(ws.applied))
	}

	items := ws.rules["t-items"]
	if items.LinesOfTableID != "t-inv" || items.LinesLinkField != "invoice" || items.ConvertedAt == 0 || items.Conversion == nil {
		t.Errorf("items %+v, want marked lines of invoices with the conversion recorded", items)
	}

	items.LinesOfTableID, items.LinesLinkField = "", ""
	ws.rules["t-items"] = items
	if err := a.convertAppLines(context.Background(), "", nil); err != nil || len(ws.applied) != 1 {
		t.Errorf("a table an admin unmarked was converted again (%d, %v)", len(ws.applied), err)
	}
}

func (f *fakeLinesStore) GetTableWorkspaceID(context.Context, string) (string, error) {
	return "ws", nil
}

func (f *fakeLinesStore) GetRolesByName(names []string, workspaceID string) ([]model.ProjectWorkspaceRole, error) {
	if f.memberRole != "table-admin" {
		return f.fakeAppExportStore.GetRolesByName(names, workspaceID)
	}

	return []model.ProjectWorkspaceRole{{ID: "r-table-admin", Name: "table-admin", Permissions: []string{model.PermissionUpdateApp, model.PermissionUpdateWorkspaceTable}}}, nil
}

func TestASavedAppConvertsItsLinesOnlyForAUserWhoMayConvertThemByHand(t *testing.T) {
	ws := &fakeLinesStore{fakeAppExportStore: &fakeAppExportStore{}, rules: map[string]model.WorkspaceTableRules{}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	builder := model.User{ID: "builder", Role: model.SystemUserRoleId}

	a.convertSavedAppLines(context.Background(), "a1", builder)
	if len(ws.applied) != 0 {
		t.Fatalf("converted %d times for an app builder without table settings rights, want none", len(ws.applied))
	}

	ws.memberRole = "table-admin"
	a.convertSavedAppLines(context.Background(), "a1", builder)
	if len(ws.applied) != 1 || ws.rules["t-items"].LinesOfTableID != "t-inv" {
		t.Errorf("converted %d times for a table admin, want items made lines of invoices once", len(ws.applied))
	}
}

func TestASavedAppConvertsItsLinesWithTheTimeOfAConversionByHand(t *testing.T) {
	ws := &fakeLinesStore{fakeAppExportStore: &fakeAppExportStore{}, rules: map[string]model.WorkspaceTableRules{}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	ws.memberRole = "table-admin"

	request, cancel := context.WithTimeout(context.Background(), time.Second)
	cancel()

	a.convertSavedAppLines(request, "a1", model.User{ID: "builder", Role: model.SystemUserRoleId})
	if len(ws.applied) != 1 || ws.applyTime < 9*time.Minute {
		t.Errorf("converted %d times with %v to run, want once with the 10 minutes of a conversion by hand", len(ws.applied), ws.applyTime)
	}
}

type linesOrderStore struct {
	fakeAccessWorkspaceStore
	order string
}

type linesNowStore struct {
	fakeAccessWorkspaceStore
	rules []model.WorkspaceTableRules
}

func (f *linesNowStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return f.rules, nil
}

func (f *linesNowStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{}, nil
}

func (f *linesNowStore) CountLines(context.Context, string) (model.LinesNow, error) {
	return model.LinesNow{Lines: 13, NoParent: 2}, nil
}

func TestTheRulesViewOfATableOfLinesCountsItsLinesNow(t *testing.T) {
	marked := model.WorkspaceTableRules{TableID: "t-items", LinesOfTableID: "t-inv", ConvertedAt: 5, Conversion: &model.LinesConvertPreview{Lines: 10, Placed: 10}}
	a := &App{Store: store.Store{Workspace: &linesNowStore{rules: []model.WorkspaceTableRules{marked}}}}

	view, appErr := a.tableRulesView(context.Background(), "ws", "t-items")
	if appErr != nil {
		t.Fatalf("view: %v", appErr)
	}

	if view.LinesNow == nil || *view.LinesNow != (model.LinesNow{Lines: 13, NoParent: 2}) {
		t.Errorf("lines now %+v, want 13 lines and 2 without a parent beside the stored conversion", view.LinesNow)
	}

	view, _ = (&App{Store: store.Store{Workspace: &linesNowStore{}}}).tableRulesView(context.Background(), "ws", "t-inv")
	if view.LinesNow != nil {
		t.Errorf("a table that is not lines was counted: %+v", view.LinesNow)
	}
}

func (f *linesOrderStore) LinesOrderSQL(context.Context, string) (string, error) { return f.order, nil }

func TestATableOfLinesWithNoSortChosenKeepsItsParentsLinesTogether(t *testing.T) {
	a := &App{Store: store.Store{Workspace: &linesOrderStore{order: "ORDER BY lines"}}}
	known := func(string) bool { return true }
	chosen := []model.SortParam{{Field: "created_at", Direction: "asc"}}

	if got := a.gridOrder(context.Background(), "t-items", nil, known, nil, nil, nil); got != "ORDER BY lines" {
		t.Errorf("no sort chosen gave %q, want the lines order", got)
	}

	if got, want := a.gridOrder(context.Background(), "t-items", chosen, known, nil, nil, nil), gridSortSQL(chosen, known, nil, nil, nil); got != want {
		t.Errorf("a chosen sort gave %q, want %q", got, want)
	}

	a.Store.Workspace = &linesOrderStore{}
	if got, want := a.gridOrder(context.Background(), "t-other", nil, known, nil, nil, nil), gridSortSQL(nil, known, nil, nil, nil); got != want {
		t.Errorf("a table that is not lines gave %q, want %q", got, want)
	}
}

// setFieldsStore holds a table without lines, keeps the rules saved and the
// fields stored again.
type setFieldsStore struct {
	fakeReadAccessStore
	rules      map[string]model.WorkspaceTableRules
	refreshed  [][]string
	pageFilter model.SQLFilter
}

func (f *setFieldsStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return slices.Collect(maps.Values(f.rules)), nil
}

func (f *setFieldsStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{"net": {FieldType: "number"}, "number": {FieldType: "text"}}}, nil
}

func (f *setFieldsStore) SaveTableRules(_ context.Context, r model.WorkspaceTableRules) error {
	f.rules[r.TableID] = r
	return nil
}

func (f *setFieldsStore) SaveTableRuleSet(_ context.Context, r model.WorkspaceTableRules) error {
	saved := f.rules[r.TableID]
	saved.TableID, saved.WorkspaceID, saved.Rules = r.TableID, r.WorkspaceID, r.Rules
	f.rules[r.TableID] = saved

	return nil
}

func (f *setFieldsStore) EnsureAutoNumberIndex(context.Context, string, string) error { return nil }

func (f *setFieldsStore) RefreshStoredValues(_ context.Context, _ string, fields []string, _ string, _ int) (string, error) {
	f.refreshed = append(f.refreshed, fields)
	return "", nil
}

func dueRule(source string) model.TableSetField {
	return model.TableSetField{Field: "due_date", Formula: model.FormulaSpec{Type: "expression", Source: source}}
}

func TestAnyTableMaySetADateByARuleAndItsRowsTakeIt(t *testing.T) {
	ws := &setFieldsStore{rules: map[string]model.WorkspaceTableRules{}}
	ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
	ws.tableOwner = map[string]string{"t-plain": "ws"}
	a := readAccessApp(&ws.fakeReadAccessStore)
	a.Store.Workspace = ws

	for _, bad := range []model.TableRules{
		{SetFields: []model.TableSetField{{Field: "net", Formula: dueRule("[net]").Formula}}},
		{SetFields: []model.TableSetField{{Field: "due_date", Formula: model.FormulaSpec{Name: "TODAY"}}}},
		{SetFields: []model.TableSetField{dueRule("[net] +")}},
	} {
		if _, appErr := a.SaveTableRules(context.Background(), "ws", "t-plain", bad, workspaceAdmin); appErr == nil || appErr.ID != "workspace.table_rules_invalid" {
			t.Errorf("rules %+v: %v, want workspace.table_rules_invalid", bad, appErr)
		}
	}

	two := model.TableRules{SetFields: []model.TableSetField{dueRule("[net]"), dueRule("[number]")}}
	if _, appErr := a.SaveTableRules(context.Background(), "ws", "t-plain", two, workspaceAdmin); appErr == nil || appErr.ID != "workspace.table_rules_two_on_field" {
		t.Errorf("two rules on the due date: %v, want workspace.table_rules_two_on_field", appErr)
	}

	totals := model.TableRules{Totals: []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-x", SourceField: "amount", Op: "SUM"}}}
	if _, appErr := a.SaveTableRules(context.Background(), "ws", "t-plain", totals, workspaceAdmin); appErr == nil || appErr.ID != "workspace.table_rules_not_lines" {
		t.Errorf("totals of a table without lines: %v, want workspace.table_rules_not_lines", appErr)
	}

	for _, bad := range []model.TableRules{{NameFrom: &model.TableNameFrom{Field: "name"}}, {NameFrom: &model.TableNameFrom{Field: "gone"}}} {
		if _, appErr := a.SaveTableRules(context.Background(), "ws", "t-plain", bad, workspaceAdmin); appErr == nil || appErr.ID != "workspace.table_rules_invalid" {
			t.Errorf("name from %q: %v, want workspace.table_rules_invalid", bad.NameFrom.Field, appErr)
		}
	}

	numbered := model.TableRules{AutoNumber: &model.TableAutoNumber{Field: "number", Padding: 4}, NameFrom: &model.TableNameFrom{Field: "number"}}
	if _, appErr := a.SaveTableRules(context.Background(), "ws", "t-plain", numbered, workspaceAdmin); appErr != nil {
		t.Fatalf("numbering a table without lines: %v", appErr)
	}

	if got := ws.rules["t-plain"].Rules; got.AutoNumber == nil || got.NameFrom == nil {
		t.Errorf("saved %+v, want the numbering and name", got)
	}

	if restricted := a.withKeptFields(context.Background(), "t-plain", nil); restricted["number"] != model.FieldAccessReadOnly {
		t.Errorf("restricted %v, want the number read-only in the grid", restricted)
	}

	rules := model.TableRules{SetFields: []model.TableSetField{dueRule(`IF([net] = "", "", [net] + 14)`)}}
	if _, appErr := a.SaveTableRules(context.Background(), "ws", "t-plain", rules, workspaceAdmin); appErr != nil {
		t.Fatalf("save: %v", appErr)
	}

	if got := ws.rules["t-plain"].Rules.SetFields; len(got) != 1 || got[0].Field != "due_date" {
		t.Errorf("saved %+v", got)
	}

	if len(ws.refreshed) != 1 || !slices.Equal(ws.refreshed[0], []string{"due_date"}) {
		t.Errorf("stored again %v, want the due date of every row", ws.refreshed)
	}

	restricted := a.withKeptFields(context.Background(), "t-plain", nil)
	if restricted["due_date"] != model.FieldAccessReadOnly {
		t.Errorf("restricted %v, want the due date read-only in the grid", restricted)
	}
}

func TestAnAppShowsTheDateATableRuleSetsReadOnly(t *testing.T) {
	app := salesApp()
	app.Sections[0].Fields = append(app.Sections[0].Fields, model.WorkspaceAppSectionField{HeaderName: "due_date"})
	app.TableRules = []model.WorkspaceTableRules{{TableID: "t-inv", Rules: model.TableRules{SetFields: []model.TableSetField{dueRule("[net]")}}}}

	applyTableRules(app)

	due := app.Sections[0].Fields[2]
	if !due.ReadOnly || due.SetFormula == nil || due.SetFormula.Source != "[net]" {
		t.Errorf("due date %+v, want it read-only with the rule's formula to preview", due)
	}

	if app.Sections[0].Fields[1].ReadOnly || app.Sections[0].AutoNumberEnabled || len(app.Sections[0].AggregationRules) > 0 {
		t.Errorf("a table that only sets a date changed the rest of the app: %+v", app.Sections[0])
	}

	if fields := usableSectionFields(app.Sections[0].Fields, map[string]string{"net": model.FieldAccessReadOnly}); !fields[2].ReadOnly {
		t.Error("a role's field access made the date the table sets editable")
	}
}

func (f *setFieldsStore) GetTableName(string) (string, error) { return "zz_plain", nil }

func (f *setFieldsStore) IsTableSingleSelect(string) (bool, error) { return false, nil }

func (f *setFieldsStore) GetTableRowsPage(_ context.Context, _ string, filter model.SQLFilter, _ []string, limit int) ([]map[string]interface{}, error) {
	f.pageFilter = filter
	return []map[string]any{{"id": "r1", "name": "INV-1", "net": "2026-10-01"}, {"id": "r2", "name": "INV-2", "net": nil}}[:min(2, limit)], nil
}

func TestASetFieldRuleIsPreviewedOnTheTablesRows(t *testing.T) {
	ws := &setFieldsStore{rules: map[string]model.WorkspaceTableRules{}}
	ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
	ws.tableOwner = map[string]string{"t-plain": "ws"}
	a := readAccessApp(&ws.fakeReadAccessStore)
	a.Store.Workspace = ws

	got, appErr := a.PreviewSetField(context.Background(), "ws", "t-plain", dueRule(`IF([net] = "", "", [net] + 14)`), workspaceAdmin)
	if appErr != nil {
		t.Fatal(appErr)
	}

	want := []model.SetFieldPreview{{ID: "r1", Name: "INV-1", Day: "2026-10-15"}, {ID: "r2", Name: "INV-2"}}
	if !slices.Equal(got, want) {
		t.Errorf("preview %+v, want %+v", got, want)
	}

	if _, appErr := a.PreviewSetField(context.Background(), "ws", "t-plain", dueRule("[net] +"), workspaceAdmin); appErr == nil || appErr.ID != "workspace.table_rules_invalid" {
		t.Errorf("a formula that does not read: %v, want workspace.table_rules_invalid", appErr)
	}

	if len(ws.refreshed) != 0 || len(ws.rules) != 0 {
		t.Error("a preview saved something")
	}
}

// The preview reads only rows the editor's row rule shows them, and names
// none of them where the editor's role hides name.
func TestASetFieldPreviewShowsOnlyWhatTheEditorSees(t *testing.T) {
	ws := &setFieldsStore{rules: map[string]model.WorkspaceTableRules{}}
	ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
	ws.tableOwner = map[string]string{"t-plain": "ws"}
	a := readAccessApp(&ws.fakeReadAccessStore)
	a.Store.Workspace = ws
	a.WorkspaceRoles = fixedRoles{rollupAccess{
		scopes: []model.RowScope{{OwnerColumn: "created_by"}},
		hidden: map[string]string{"name": model.FieldAccessHidden},
	}}

	got, appErr := a.PreviewSetField(context.Background(), "ws", "t-plain", dueRule(`IF([net] = "", "", [net] + 14)`), workspaceAdmin)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if ws.pageFilter.SQL == "" || len(ws.pageFilter.Args) != 1 || ws.pageFilter.Args[0] != workspaceAdmin.ID {
		t.Errorf("read the rows with %+v, want the editor's own rows", ws.pageFilter)
	}

	want := []model.SetFieldPreview{{ID: "r1", Day: "2026-10-15"}, {ID: "r2"}}
	if !slices.Equal(got, want) {
		t.Errorf("preview %+v, want %+v", got, want)
	}
}
