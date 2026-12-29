// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

var appSubmitTables = []string{
	"workspace_app_submission_links", "workspace_app_submissions", "workspace_app_sessions",
	"workspace_row_locks", "workspace_attachments",
}

func appSessionWrite(linkTo string) model.AppSessionWrite {
	session := model.WorkspaceAppSession{ID: "session-1", AppID: "app-1", SubmittedBy: "u1", SubmittedAt: 100}

	return model.AppSessionWrite{
		Session: session,
		Rows: []model.AppRowWrite{
			{ID: "new-b", WorkspaceID: "ws", TableID: "t-b", TableName: "zz_links_b", CreatedAt: 100, Values: map[string]any{"name": "Parent"}},
			{
				ID: "new-a", WorkspaceID: "ws", TableID: "t-a", TableName: "zz_links_a", CreatedAt: 100,
				Values:      map[string]any{"name": "Child", "created_by": "u1"},
				Links:       map[string][]string{"related": {linkTo}},
				LockFields:  []string{"name"},
				Attachments: []model.WorkspaceAttachment{{ID: "file-1", WorkspaceID: "ws", TableID: "t-a", TaskID: "new-a", Name: "a.pdf"}},
			},
		},
		Submissions: []model.WorkspaceAppSubmission{
			{ID: "sub-b", SessionID: "session-1", AppID: "app-1", SectionID: "sec-form", TaskID: "new-b"},
			{ID: "sub-a", SessionID: "session-1", AppID: "app-1", SectionID: "sec-rep", TaskID: "new-a", ParentTaskID: "new-b"},
		},
		Links: []model.WorkspaceAppSubmissionLink{{ID: "link-1", SessionID: "session-1", AppID: "app-1", SectionID: "sec-list", RecordID: "a1"}},
	}
}

func TestCreateAppSessionWritesRowsLinkedToEachOther(t *testing.T) {
	w := setupTaskLinks(t)
	cleanTables(t, appSubmitTables...)

	if err := w.CreateAppSession(context.Background(), appSessionWrite("new-b")); err != nil {
		t.Fatalf("CreateAppSession: %v", err)
	}

	if got := linksOf(t, "new-a"); !slices.Equal(got, []string{"new-b"}) {
		t.Errorf("links %v, want the parent written before it", got)
	}

	checks := map[string]string{
		"rows":        "SELECT COUNT(*) FROM zz_links_a WHERE id = 'new-a' AND created_by = 'u1'",
		"updated at":  "SELECT COUNT(*) FROM zz_links_a WHERE id = 'new-a' AND updated_at = 100",
		"locks":       "SELECT COUNT(*) FROM workspace_row_locks WHERE row_id = 'new-a' AND field_name = 'name'",
		"attachments": "SELECT COUNT(*) FROM workspace_attachments WHERE id = 'file-1' AND task_id = 'new-a'",
		"session":     "SELECT COUNT(*) FROM workspace_app_sessions WHERE id = 'session-1'",
		"submissions": "SELECT COUNT(*) FROM workspace_app_submissions WHERE id = 'sub-a' AND parent_task_id = 'new-b'",
		"links":       "SELECT COUNT(*) FROM workspace_app_submission_links WHERE id = 'link-1'",
	}
	for what, query := range checks {
		if n := countRows(t, testDB, query); n != 1 {
			t.Errorf("%s: found %d, want 1", what, n)
		}
	}
}

func TestCreateAppSessionWritesNothingWhenALinkFails(t *testing.T) {
	w := setupTaskLinks(t)
	cleanTables(t, appSubmitTables...)

	err := w.CreateAppSession(context.Background(), appSessionWrite("missing"))
	if !errors.Is(err, model.ErrLinkTargetMissing) {
		t.Fatalf("CreateAppSession = %v, want ErrLinkTargetMissing", err)
	}

	for _, query := range []string{
		"SELECT COUNT(*) FROM zz_links_b WHERE id = 'new-b'",
		"SELECT COUNT(*) FROM zz_links_a WHERE id = 'new-a'",
		"SELECT COUNT(*) FROM workspace_row_locks",
		"SELECT COUNT(*) FROM workspace_attachments",
		"SELECT COUNT(*) FROM workspace_app_sessions",
		"SELECT COUNT(*) FROM workspace_app_submissions",
		"SELECT COUNT(*) FROM workspace_app_submission_links",
	} {
		if n := countRows(t, testDB, query); n != 0 {
			t.Errorf("%s: kept %d, want none", query, n)
		}
	}
}
