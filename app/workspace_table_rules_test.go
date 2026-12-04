// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

// salesApp is an invoice form with a repeating section of its lines, each
// section with rules of its own.
func salesApp() *model.WorkspaceApp {
	return &model.WorkspaceApp{
		Name: "Sales",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-inv", Name: "Invoice", TableID: "t-inv", SectionType: "form",
				AutoNumberEnabled: true, AutoNumberField: "number", AutoNumberPrefix: "APP-", AutoNumberPadding: 3,
				AggregationRules: []model.AggregationRule{{TargetField: "net", SourceSectionID: "sec-items", SourceField: "amount", Op: "SUM"}},
				Fields:           []model.WorkspaceAppSectionField{{HeaderName: "number"}, {HeaderName: "net"}},
			},
			{
				ID: "sec-items", Name: "Items", TableID: "t-items", SectionType: "repeating",
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "invoice", FieldType: "link", ParentTableID: "t-inv"},
					{HeaderName: "product", FieldType: "link", ParentTableID: "t-prod"},
					{HeaderName: "rate", FetchFromField: "product", FetchFromCol: "price"},
					{HeaderName: "qty", FetchFromField: "product", FetchFromCol: "pack"},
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
			},
		},
	}
}

func TestAMarkedTableGivesTheAppItsRules(t *testing.T) {
	app := salesApp()
	app.TableRules = markedRules()

	applyTableRules(app)

	inv, items := app.Sections[0], app.Sections[1]
	if !inv.RulesFromTable || !items.RulesFromTable || items.LinesOfTableID != "t-inv" || items.LinesLinkField != "invoice" {
		t.Fatalf("sections not marked as ruled by their tables: %+v / %+v", inv, items)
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

func TestAnUnmarkedTableKeepsTheAppsRules(t *testing.T) {
	app := salesApp()
	app.TableRules = []model.WorkspaceTableRules{{TableID: "t-inv", Rules: model.TableRules{AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "X-"}}}}

	applyTableRules(app)

	if app.Sections[0].RulesFromTable || app.Sections[0].AutoNumberPrefix != "APP-" || len(app.Sections[0].AggregationRules) != 1 {
		t.Errorf("an app on tables with no lines lost its own rules: %+v", app.Sections[0])
	}
}

func TestSavingAnAppKeepsTheRulesItStoredForAMarkedTable(t *testing.T) {
	current := salesApp()
	current.TableRules = markedRules()

	sent := salesApp()
	sent.TableRules = markedRules()
	applyTableRules(sent)

	keepSectionRules(sent.Sections, current)

	if sent.Sections[0].AutoNumberPrefix != "APP-" || sent.Sections[0].AggregationRules[0].TargetField != "net" {
		t.Errorf("invoice section saved %+v, want its own stored rules", sent.Sections[0])
	}

	if f := sent.Sections[1].Fields[3]; f.FetchFromField != "product" || f.FetchFromCol != "pack" {
		t.Errorf("qty saved fetching %s.%s, want product.pack", f.FetchFromField, f.FetchFromCol)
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
	parentTableID := appParentTableID(submitted, sections)
	markLinesParents(submitted, sections)

	if parentTableID != "" {
		t.Fatalf("two forms give the plain parent rule %q, want none", parentTableID)
	}

	if !sections["sec-items"].fillsParentLink("invoice", parentTableID) || sections["sec-items"].fillsParentLink("product", parentTableID) {
		t.Errorf("the lines' invoice link is not filled in, or another link is")
	}
}

type linesOrderStore struct {
	fakeAccessWorkspaceStore
	order string
}

func (f *linesOrderStore) LinesOrderSQL(context.Context, string) (string, error) { return f.order, nil }

func TestATableOfLinesWithNoSortChosenKeepsItsParentsLinesTogether(t *testing.T) {
	a := &App{Store: store.Store{Workspace: &linesOrderStore{order: "ORDER BY lines"}}}
	known := func(string) bool { return true }
	chosen := []model.SortParam{{Field: "created_at", Direction: "asc"}}

	if got := a.gridOrder(context.Background(), "t-items", nil, known); got != "ORDER BY lines" {
		t.Errorf("no sort chosen gave %q, want the lines order", got)
	}

	if got, want := a.gridOrder(context.Background(), "t-items", chosen, known), gridSortSQL(chosen, known); got != want {
		t.Errorf("a chosen sort gave %q, want %q", got, want)
	}

	a.Store.Workspace = &linesOrderStore{}
	if got, want := a.gridOrder(context.Background(), "t-other", nil, known), gridSortSQL(nil, known); got != want {
		t.Errorf("a table that is not lines gave %q, want %q", got, want)
	}
}
