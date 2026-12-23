// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"testing"

	"github.com/twigex/twigex/model"
)

// A form tab's new name reaches only those whose roles show them form tabs.
func TestAFormTabRenameReachesOnlyThoseWhoSeeFormTabs(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	ctx := context.Background()

	if _, err := s.db.Exec("UPDATE workspace_roles SET permissions = 'update_task create_task delete_task views_grid' WHERE workspace_id = ? AND name = 'clerk'", s.ws); err != nil {
		t.Fatal(err)
	}

	formID := model.NewID()
	if _, err := s.db.Exec(`INSERT INTO workspace_view (id, workspace_id, table_id, view_type, parent_table_id, name, item_order, created_by, created_at, updated_at, deleted_at, is_public)
		VALUES (?, ?, ?, 'form', '', 'Order form', '', ?, 1, 1, 0, 1)`, formID, s.ws, s.orders, s.boss.ID); err != nil {
		t.Fatal(err)
	}

	s.heard(s.boss)
	s.heard(s.clerk)
	s.heard(s.viewer)

	s.a.publishViewRenamed(ctx, s.ws, s.orders, formID, "form", "Secret form name")

	renamed := func(user model.User) bool {
		for _, change := range s.heard(user) {
			if change["type"] == "VIEW_RENAMED" && change["view_id"] == formID {
				return true
			}
		}

		return false
	}

	if renamed(s.clerk) {
		t.Error("a member whose role shows no form tabs heard the form tab's new name")
	}

	for _, user := range []model.User{s.boss, s.viewer} {
		if !renamed(user) {
			t.Errorf("%s did not hear the form tab's new name", user.Username)
		}
	}
}
