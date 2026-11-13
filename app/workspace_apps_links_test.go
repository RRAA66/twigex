// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"encoding/csv"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

// A submitted order links two clients; the viewer sees only their own
// clients, so the other's name must not reach them.
type fakeLinkedSubmissionStore struct {
	*fakeAppExportStore
	t *testing.T
}

func (f *fakeLinkedSubmissionStore) GetTableColumnTypes(table string) ([]*sql.ColumnType, error) {
	return columnTypes(f.t, "id", "name", "client"), nil
}

func (f *fakeLinkedSubmissionStore) GetTableHeaderMeta(string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{
		Fields:       map[string]model.WorkspaceFieldData{"client": {ID: "f-client", Name: "client", FieldType: "link"}},
		Links:        map[string]string{"client": "j-client"},
		LinkedTables: map[string]model.LinkedTableMeta{"j-client": {ParentTableID: "t-clients"}},
	}, nil
}

func (f *fakeLinkedSubmissionStore) GetLinkedIDsBatch(_ context.Context, _ string, taskIDs []string) (map[string][]model.LinkedItem, error) {
	links := map[string][]model.LinkedItem{}
	for _, id := range taskIDs {
		links[id] = []model.LinkedItem{{ID: "mine", Name: "Acme"}, {ID: "theirs", Name: "Secret Ltd"}}
	}
	return links, nil
}

func (f *fakeLinkedSubmissionStore) RowsMatching(_ context.Context, table string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	visible := map[string]bool{}
	for _, id := range ids {
		visible[id] = table != "t-clients" || id == "mine"
	}
	return visible, nil
}

func linkedSubmissionApp(t *testing.T) *App {
	ws := &fakeLinkedSubmissionStore{
		t: t,
		fakeAppExportStore: &fakeAppExportStore{
			app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{{
				ID: "sec-order", Name: "Order", TableID: "t-order", SectionType: "form",
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "client", Label: "Client", Visible: true, FieldType: "link", ParentTableID: "t-clients"}},
			}}},
			sessions:    []model.WorkspaceAppSession{{ID: "sess1"}},
			submissions: []model.WorkspaceAppSubmission{{SessionID: "sess1", SectionID: "sec-order", TaskID: "task-1"}},
			rows:        map[string]map[string]interface{}{"task-1": {"id": "task-1", "name": "Order 1"}},
		},
	}

	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{ownOnly: "t-clients"}}

	return a
}

func TestSessionDetailHidesLinkedRecordsTheViewerMayNotSee(t *testing.T) {
	a := linkedSubmissionApp(t)

	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("GetSessionDetail: %v", appErr)
	}

	got := detail.Sections[0].Tasks[0]["client"]
	want := []model.LinkedItem{{ID: "mine", Name: "Acme"}, {ID: "theirs", Restricted: true}}
	if links, ok := got.([]model.LinkedItem); !ok || !slices.Equal(links, want) {
		t.Errorf("client = %#v, want %v", got, want)
	}
}

func TestExportAppSessionsCSVHidesLinkedRecordsTheViewerMayNotSee(t *testing.T) {
	a := linkedSubmissionApp(t)

	out, appErr := a.ExportAppSessionsCSV(context.Background(), "app1", "ws1", model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("ExportAppSessionsCSV: %v", appErr)
	}

	records, err := csv.NewReader(strings.NewReader(string(out))).ReadAll()
	if err != nil {
		t.Fatalf("read CSV: %v", err)
	}

	if len(records) != 2 || records[1][3] != "Acme" {
		t.Errorf("CSV = %v, want the client column to hold only Acme", records)
	}
}
