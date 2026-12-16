// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

// clientLinkMeta gives a table the link fields to the tables named, each
// through its own link table.
func clientLinkMeta(links map[string]string, single ...string) *model.TableHeaderMeta {
	meta := &model.TableHeaderMeta{
		Fields:           map[string]model.WorkspaceFieldData{},
		Links:            map[string]string{},
		LinkedTables:     map[string]model.LinkedTableMeta{},
		SingleLinkFields: map[string]bool{},
	}

	for col, tableID := range links {
		meta.Fields[col] = model.WorkspaceFieldData{Name: col, FieldType: "link"}
		meta.Links[col] = "l-" + col
		meta.LinkedTables["l-"+col] = model.LinkedTableMeta{ParentTableID: tableID}
	}

	meta.Fields["status"] = model.WorkspaceFieldData{Name: "status", FieldType: "status"}
	meta.Links["status"] = "l-status"
	meta.LinkedTables["l-status"] = model.LinkedTableMeta{ParentTableID: "t-clients"}
	for _, col := range single {
		meta.SingleLinkFields[col] = true
	}

	return meta
}

func TestAListPickBecomesTheOrdersClientLink(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{ID: "sec-list", AppID: "app1", TableID: "t-clients", SectionType: "list"},
		},
	}
	base := &fakeAppSubmitStore{app: app, headerMeta: clientLinkMeta(map[string]string{"client": "t-clients", "vendor": "t-vendors"})}
	ws := &fakePickedRecordStore{fakeAppSubmitStore: base, visible: map[string]bool{"c1": true, "c2": true}}
	a := newSubmitAppTestApp(base, &fakeAuthCounter{})
	a.Store.Workspace = ws

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
		{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
		{SectionID: "sec-list", LinkedItems: []string{"c1", "hidden", "c2"}},
	}}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	links := map[string][]string{}
	for _, lc := range base.linkCalls {
		links[lc.field] = lc.add
	}

	if !slices.Equal(links["client"], []string{"c1", "c2"}) || len(links) != 1 {
		t.Errorf("order links %v, want client [c1 c2]: the picks the user may see", links)
	}

	if len(ws.links) != 2 {
		t.Errorf("submission keeps %d picks, want 2", len(ws.links))
	}
}

func TestAListPickIsLinkedOnlyWhereItsLinkIsPlain(t *testing.T) {
	form := &appSubmitSection{WorkspaceAppSection: model.WorkspaceAppSection{ID: "sec-form", TableID: "t-order", SectionType: "form"}}
	rep := &appSubmitSection{WorkspaceAppSection: model.WorkspaceAppSection{ID: "sec-rep", TableID: "t-items", SectionType: "repeating"}}
	limited := &appSubmitSection{
		WorkspaceAppSection: model.WorkspaceAppSection{ID: "sec-form", TableID: "t-order", SectionType: "form"},
		restricted:          map[string]string{"client": model.FieldAccessReadOnly},
	}

	for _, tc := range []struct {
		name  string
		meta  *model.TableHeaderMeta
		added []*appSubmitRow
		picks []string
		sent  []string
		want  []string
	}{
		{"one link to the list", clientLinkMeta(map[string]string{"client": "t-clients"}), []*appSubmitRow{{section: form}}, []string{"c1"}, nil, []string{"c1"}},
		{"two links to the list", clientLinkMeta(map[string]string{"client": "t-clients", "payer": "t-clients"}), []*appSubmitRow{{section: form}}, []string{"c1"}, nil, nil},
		{"a link the user may not edit", clientLinkMeta(map[string]string{"client": "t-clients"}), []*appSubmitRow{{section: limited}}, []string{"c1"}, nil, nil},
		{"a link filled in the form", clientLinkMeta(map[string]string{"client": "t-clients"}), []*appSubmitRow{{section: form}}, []string{"c1"}, []string{"c9"}, []string{"c9"}},
		{"a single link given two", clientLinkMeta(map[string]string{"client": "t-clients"}, "client"), []*appSubmitRow{{section: form}}, []string{"c1", "c2"}, nil, nil},
		{"a single link given one", clientLinkMeta(map[string]string{"client": "t-clients"}, "client"), []*appSubmitRow{{section: form}}, []string{"c1"}, nil, []string{"c1"}},
		{"the forms row, not the lines", clientLinkMeta(map[string]string{"client": "t-clients"}), []*appSubmitRow{{section: form}, {section: rep}}, []string{"c1"}, nil, []string{"c1"}},
		{"lines when there is no form", clientLinkMeta(map[string]string{"client": "t-clients"}), []*appSubmitRow{{section: rep}}, []string{"c1"}, nil, []string{"c1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newSubmitAppTestApp(&fakeAppSubmitStore{headerMeta: tc.meta}, &fakeAuthCounter{})

			write := &model.AppSessionWrite{}
			for range tc.added {
				write.Rows = append(write.Rows, model.AppRowWrite{Links: map[string][]string{}})
			}

			if tc.sent != nil {
				write.Rows[0].Links["client"] = tc.sent
			}

			for _, id := range tc.picks {
				write.Links = append(write.Links, model.WorkspaceAppSubmissionLink{TableID: "t-clients", RecordID: id})
			}

			if appErr := a.linkListPicks(*testAppUser, write, tc.added); appErr != nil {
				t.Fatal(appErr)
			}

			if got := write.Rows[0].Links["client"]; !slices.Equal(got, tc.want) {
				t.Errorf("client link %v, want %v", got, tc.want)
			}

			if len(write.Rows) > 1 && len(write.Rows[1].Links) != 0 {
				t.Errorf("line links %v, want none", write.Rows[1].Links)
			}
		})
	}
}

func TestAListPickOutsideTheRolesRecordLimitIsRefused(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{ID: "sec-list", AppID: "app1", TableID: "t-clients", SectionType: "list"},
		},
	}
	base := &fakeAppSubmitStore{app: app, headerMeta: clientLinkMeta(map[string]string{"client": "t-clients"})}
	ws := &fakePickedRecordStore{fakeAppSubmitStore: base, visible: map[string]bool{"c1": true, "c2": true}}
	a := newSubmitAppTestApp(base, &fakeAuthCounter{})
	a.Store.Workspace = ws
	a.WorkspaceRoles = recordLimitAccess{limits: map[string][]string{"t-clients": {"c1"}}}

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
		{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
		{SectionID: "sec-list", LinkedItems: []string{"c2"}},
	}}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil || appErr.ID != "workspace.record_not_allowed" {
		t.Fatalf("got %v, want workspace.record_not_allowed", appErr)
	}

	if len(base.linkCalls) != 0 {
		t.Errorf("order links %+v, want none", base.linkCalls)
	}
}
