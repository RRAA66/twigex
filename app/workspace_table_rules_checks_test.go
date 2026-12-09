// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"testing"

	"github.com/twigex/twigex/model"
)

// checksStore holds tb1, which links to one record of tb2 and to many, and
// tb2, which links back; and invoices whose lines are items.
type checksStore struct {
	setFieldsStore
}

func (f *checksStore) GetTableHeaderMeta(_ context.Context, tableID string) (*model.TableHeaderMeta, error) {
	field := func(fieldType string) model.WorkspaceFieldData { return model.WorkspaceFieldData{FieldType: fieldType} }

	return map[string]*model.TableHeaderMeta{
		"tb1": {
			Fields: map[string]model.WorkspaceFieldData{
				"invoice_nr": {DisplayName: "InvoiceNR", FieldType: "text"}, "note": field("text"), "amount": field("number"),
				"total": field("calculations"), "day": field("date"), "tb2": field("link"), "many": field("link"), "status": field("single select"),
			},
			Links:            map[string]string{"tb2": "j-tb2", "many": "j-many", "status": "o-status"},
			LinkedTables:     map[string]model.LinkedTableMeta{"j-tb2": {ParentTableID: "tb2"}, "j-many": {ParentTableID: "tb2"}, "o-status": {ParentTableID: "tb1", SingleSelect: true}},
			SingleLinkFields: map[string]bool{"tb2": true},
		},
		"tb2": {
			Fields: map[string]model.WorkspaceFieldData{
				"tb1": field("link"), "title": field("text"), "price": field("decimal"), "when": field("date"), "doc": field("file"), "calc": field("calculations"),
			},
			Links:        map[string]string{"tb1": "j-back"},
			LinkedTables: map[string]model.LinkedTableMeta{"j-back": {ParentTableID: "tb1"}},
		},
		"t-inv":   {Fields: map[string]model.WorkspaceFieldData{"net": field("decimal"), "number": field("text"), "calc": field("calculations")}},
		"t-items": {Fields: map[string]model.WorkspaceFieldData{"amount": field("number"), "doubled": field("calculations"), "title": field("text")}},
	}[tableID], nil
}

func checksApp() (*App, *checksStore) {
	ws := &checksStore{setFieldsStore{rules: map[string]model.WorkspaceTableRules{
		"t-items": {TableID: "t-items", LinesOfTableID: "t-inv", LinesLinkField: "invoice"},
	}}}
	ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
	ws.tableOwner = map[string]string{"tb1": "ws", "t-inv": "ws"}
	a := readAccessApp(&ws.fakeReadAccessStore)
	a.Store.Workspace = ws

	return a, ws
}

func TestTableRulesThatWriteNonsenseAreRefusedByKindAndField(t *testing.T) {
	a, _ := checksApp()
	fetch := func(field, link, col string) []model.TableFetchRule {
		return []model.TableFetchRule{{Field: field, LinkField: link, Col: col}}
	}
	number := &model.TableAutoNumber{Field: "invoice_nr", Prefix: "INV-", Padding: 4}
	date := func(field, source string) model.TableSetField {
		return model.TableSetField{Field: field, Formula: model.FormulaSpec{Type: "expression", Source: source}}
	}
	total := func(target, source string) model.TableTotalRule {
		return model.TableTotalRule{TargetField: target, LinesTableID: "t-items", SourceField: source, Op: "SUM"}
	}

	for _, c := range []struct {
		name, table string
		rules       model.TableRules
		want, field string
	}{
		{"a fetch into the numbered field", "tb1", model.TableRules{AutoNumber: number, FetchFrom: fetch("invoice_nr", "tb2", "tb1")}, "workspace.table_rules_two_on_field", "InvoiceNR"},
		{"a fetch of the link back", "tb1", model.TableRules{FetchFrom: fetch("invoice_nr", "tb2", "tb1")}, "workspace.table_rules_fetch_col", "InvoiceNR"},
		{"a fetch through a dropdown", "tb1", model.TableRules{FetchFrom: fetch("note", "status", "name")}, "workspace.table_rules_fetch_link", "note"},
		{"a fetch through a link to many", "tb1", model.TableRules{FetchFrom: fetch("note", "many", "title")}, "workspace.table_rules_fetch_link", "note"},
		{"a fetch through a plain field", "tb1", model.TableRules{FetchFrom: fetch("note", "day", "title")}, "workspace.table_rules_fetch_link", "note"},
		{"a fetch of a file", "tb1", model.TableRules{FetchFrom: fetch("note", "tb2", "doc")}, "workspace.table_rules_fetch_col", "note"},
		{"a fetch of a calculation", "tb1", model.TableRules{FetchFrom: fetch("note", "tb2", "calc")}, "workspace.table_rules_fetch_col", "note"},
		{"a fetch of a field the table lacks", "tb1", model.TableRules{FetchFrom: fetch("note", "tb2", "gone")}, "workspace.table_rules_fetch_col", "note"},
		{"a fetch of text into a number", "tb1", model.TableRules{FetchFrom: fetch("amount", "tb2", "title")}, "workspace.table_rules_fetch_field", "amount"},
		{"a fetch into a calculation", "tb1", model.TableRules{FetchFrom: fetch("total", "tb2", "price")}, "workspace.table_rules_fetch_field", "total"},
		{"a fetch into a dropdown", "tb1", model.TableRules{FetchFrom: fetch("status", "tb2", "title")}, "workspace.table_rules_fetch_field", "status"},
		{"two fetches into one field", "tb1", model.TableRules{FetchFrom: append(fetch("note", "tb2", "title"), fetch("note", "tb2", "name")...)}, "workspace.table_rules_two_on_field", "note"},
		{"numbering a number", "tb1", model.TableRules{AutoNumber: &model.TableAutoNumber{Field: "amount", Padding: 4}}, "workspace.table_rules_number_field", "amount"},
		{"numbering a calculation", "tb1", model.TableRules{AutoNumber: &model.TableAutoNumber{Field: "total", Padding: 4}}, "workspace.table_rules_number_field", "total"},
		{"a name through a link to many", "tb1", model.TableRules{NameFrom: &model.TableNameFrom{Field: "many"}}, "workspace.table_rules_name_field", "many"},
		{"a name from a calculation", "tb1", model.TableRules{NameFrom: &model.TableNameFrom{Field: "total"}}, "workspace.table_rules_name_field", "total"},
		{"a date that reads itself", "tb1", model.TableRules{SetFields: []model.TableSetField{date("due_date", "[due_date] + 1")}}, "workspace.table_rules_date_reads_itself", "Due date"},
		{"dates that read each other", "tb1", model.TableRules{SetFields: []model.TableSetField{date("start_date", "[due_date] - 1"), date("due_date", "[start_date] + 1")}}, "workspace.table_rules_date_reads_itself", "Start date"},
		{"a total into text", "t-inv", model.TableRules{Totals: []model.TableTotalRule{total("number", "amount")}}, "workspace.table_rules_total_field", "number"},
		{"a total into a calculation", "t-inv", model.TableRules{Totals: []model.TableTotalRule{total("calc", "amount")}}, "workspace.table_rules_total_field", "calc"},
		{"a total of text", "t-inv", model.TableRules{Totals: []model.TableTotalRule{total("net", "title")}}, "workspace.table_rules_total_field", "net"},
		{"two totals into one field", "t-inv", model.TableRules{Totals: []model.TableTotalRule{total("net", "amount"), total("net", "doubled")}}, "workspace.table_rules_two_on_field", "net"},
		{"a total into the numbered field", "t-inv", model.TableRules{AutoNumber: &model.TableAutoNumber{Field: "number", Padding: 4}, Totals: []model.TableTotalRule{total("number", "amount")}}, "workspace.table_rules_two_on_field", "number"},
	} {
		_, appErr := a.SaveTableRules(context.Background(), "ws", c.table, c.rules, workspaceAdmin)
		if appErr == nil || appErr.ID != c.want || appErr.Values["field"] != c.field {
			t.Errorf("%s: %+v, want %s on %q", c.name, appErr, c.want, c.field)
		}
	}
}

func TestTableRulesThatFitTheirFieldsAreSaved(t *testing.T) {
	a, ws := checksApp()
	date := func(field, source string) model.TableSetField {
		return model.TableSetField{Field: field, Formula: model.FormulaSpec{Type: "expression", Source: source}}
	}

	for table, rules := range map[string]model.TableRules{
		"tb1": {
			AutoNumber: &model.TableAutoNumber{Field: "invoice_nr", Prefix: "INV-", Padding: 4},
			FetchFrom: []model.TableFetchRule{
				{Field: "note", LinkField: "tb2", Col: "price"}, {Field: "day", LinkField: "tb2", Col: "when"},
			},
			SetFields: []model.TableSetField{date("start_date", "[day]"), date("due_date", "[start_date] + 14")},
			NameFrom:  &model.TableNameFrom{Field: "status"},
		},
		"t-inv": {Totals: []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-items", SourceField: "doubled", Op: "SUM"}}},
	} {
		if _, appErr := a.SaveTableRules(context.Background(), "ws", table, rules, workspaceAdmin); appErr != nil {
			t.Errorf("%s: %v", table, appErr)
		}
	}

	for _, name := range []string{"tb2", "invoice_nr"} {
		rules := model.TableRules{NameFrom: &model.TableNameFrom{Field: name}}
		if _, appErr := a.SaveTableRules(context.Background(), "ws", "tb1", rules, workspaceAdmin); appErr != nil {
			t.Errorf("name from %s: %v", name, appErr)
		}
	}

	if got := ws.rules["t-inv"].Rules.Totals; len(got) != 1 {
		t.Errorf("saved totals %+v", got)
	}
}

func TestALinkTheRulesFetchOrNameThroughStaysALinkToOneRecord(t *testing.T) {
	a, ws := checksApp()
	ws.rules["tb1"] = model.WorkspaceTableRules{TableID: "tb1", Rules: model.TableRules{FetchFrom: []model.TableFetchRule{{Field: "note", LinkField: "tb2", Col: "title"}}}}

	if appErr := a.checkLinkNotInRules(context.Background(), "tb1", "tb2"); appErr == nil || appErr.ID != "workspace.link_used_by_rules" {
		t.Errorf("a fetch's link: %v, want workspace.link_used_by_rules", appErr)
	}

	ws.rules["tb1"] = model.WorkspaceTableRules{TableID: "tb1", Rules: model.TableRules{NameFrom: &model.TableNameFrom{Field: "tb2"}}}
	if appErr := a.checkLinkNotInRules(context.Background(), "tb1", "tb2"); appErr == nil || appErr.ID != "workspace.link_used_by_rules" {
		t.Errorf("the name's link: %v, want workspace.link_used_by_rules", appErr)
	}

	if appErr := a.checkLinkNotInRules(context.Background(), "tb1", "many"); appErr != nil {
		t.Errorf("a link no rule uses: %v", appErr)
	}
}

func TestMarkingLinesRefusesACircleAndNestingTooDeep(t *testing.T) {
	a, ws := checksApp()
	ws.rules = map[string]model.WorkspaceTableRules{
		"b": {TableID: "b", LinesOfTableID: "a"},
		"c": {TableID: "c", LinesOfTableID: "b"},
		"y": {TableID: "y", LinesOfTableID: "x"},
	}

	for _, c := range []struct{ table, parent, want string }{
		{"a", "c", "workspace.lines_cycle"},
		{"x", "c", "workspace.lines_too_deep"},
		{"z", "c", ""},
		{"x", "b", ""},
	} {
		appErr := a.checkLinesDepth(context.Background(), c.table, c.parent)
		if got := ""; appErr != nil {
			got = appErr.ID
			if got != c.want {
				t.Errorf("%s as lines of %s: %s, want %q", c.table, c.parent, got, c.want)
			}
		} else if c.want != "" {
			t.Errorf("%s as lines of %s: accepted, want %s", c.table, c.parent, c.want)
		}
	}
}
