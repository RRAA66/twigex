// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

const leakCheckBudget = 200 * time.Millisecond

// ownRowsRoles gives the members of the user role only the rows assigned to
// them, so each of them has a row scope of their own. A line shows only when
// its order does too.
type ownRowsRoles struct{ *limitedRoles }

func (r ownRowsRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	if slices.ContainsFunc(in.Roles, func(role model.ProjectWorkspaceRole) bool { return role.Name == "user" }) {
		return ownRowsAccess{}
	}

	return r.limitedRoles.Resolve(in)
}

type ownRowsAccess struct{ openAccess }

func (ownRowsAccess) RowScopes(string) []model.RowScope {
	return []model.RowScope{{OwnerColumn: "assignee"}}
}

// countingWorkspace counts the reads the leak check could make once for each
// member.
type countingWorkspace struct {
	store.WorkspaceStore
	reads atomic.Int64
}

func (c *countingWorkspace) IsMember(workspaceID, userID string) (bool, error) {
	c.reads.Add(1)
	return c.WorkspaceStore.IsMember(workspaceID, userID)
}

func (c *countingWorkspace) UserHasAnyGroupAccess(workspaceID, userID string) (bool, error) {
	c.reads.Add(1)
	return c.WorkspaceStore.UserHasAnyGroupAccess(workspaceID, userID)
}

func (c *countingWorkspace) RowsMatching(ctx context.Context, tableName string, ids []string, filter model.SQLFilter) (map[string]bool, error) {
	c.reads.Add(1)
	return c.WorkspaceStore.RowsMatching(ctx, tableName, ids, filter)
}

func (c *countingWorkspace) RowsMatchingEach(ctx context.Context, tableName string, ids []string, filters []model.SQLFilter) ([]map[string]bool, error) {
	c.reads.Add(1)
	return c.WorkspaceStore.RowsMatchingEach(ctx, tableName, ids, filters)
}

// The leak check of a big channel reads in bulk: its reads do not grow with
// the members, and it still blocks exactly those who cannot see the row. Run
// with TWIGEX_PERF=1 it seeds 2,000 members and holds the check to its budget.
func TestTheLeakCheckOfABigChannelReadsInBulk(t *testing.T) {
	members := 200
	if os.Getenv("TWIGEX_PERF") == "1" {
		members = 2000
	}

	s := newAutomationScene(t)
	ctx := context.Background()
	s.a.WorkspaceRoles = ownRowsRoles{s.a.WorkspaceRoles.(*limitedRoles)}

	row := s.lineIDs[0]
	assignee := s.seedMembers(members)[0]
	for tableID, id := range map[string]string{s.lines: row, s.orders: s.orderIDs[0]} {
		if _, err := s.db.Exec("UPDATE `"+s.tableName(tableID)+"` SET assignee = ? WHERE id = ?", assignee, id); err != nil {
			t.Fatal(err)
		}
	}

	counting := &countingWorkspace{WorkspaceStore: s.a.Store.Workspace}
	s.a.Store.Workspace = counting

	auto := &model.Automation{Name: "x", WorkspaceID: s.ws, ScopeType: model.AutomationScopeTable, ScopeID: s.lines}
	cfg := model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"}

	var took []time.Duration
	var post *automationPost
	for range perfRuns {
		counting.reads.Store(0)
		started := time.Now()

		var err error
		if post, err = s.a.prepareAutomationPost(ctx, auto, s.boss, cfg, []string{row}); err != nil {
			t.Fatal(err)
		}

		took = append(took, time.Since(started))
		if n := counting.reads.Load(); n > 5 {
			t.Errorf("the leak check of %d members read %d times, want a few", members+2, n)
		}
	}

	slices.Sort(took)
	median := took[perfRuns/2]
	t.Logf("leak check of a channel of %d members: median %v", members+2, median)

	want := members - 1
	if len(post.blocked) != want {
		t.Errorf("%d blocked, want %d: every seeded member but the assignee", len(post.blocked), want)
	}

	if slices.ContainsFunc(post.blocked, func(u model.User) bool { return u.ID == assignee || u.ID == s.boss.ID || u.ID == s.clerk.ID }) {
		t.Error("blocked a member who sees the row")
	}

	if os.Getenv("TWIGEX_PERF") == "1" && median > leakCheckBudget {
		t.Errorf("the leak check of %d members took %v, budget %v", members+2, median, leakCheckBudget)
	}
}

// seedMembers adds n users to the channel, every other one to the workspace
// under the user role starting with the first, and gives their ids.
func (s *automationScene) seedMembers(n int) []string {
	s.t.Helper()

	var ids []string
	now := time.Now().UnixMilli()
	for chunk := range slices.Chunk(make([]struct{}, n), 500) {
		var users, members, inWorkspace []string
		var userArgs, memberArgs, workspaceArgs []any
		for i := range chunk {
			id := model.NewID()
			ids = append(ids, id)
			users = append(users, "(?, ?, 'system_user', '', '', ?, ?, 'Test', '{}', 0, '', ?, ?, 0, '')")
			userArgs = append(userArgs, id, id+"@example.com", "u"+id, "u"+id, now, now)
			members = append(members, "(?, ?, ?, 'member', '{}', 0, 0, 0, ?, ?)")
			memberArgs = append(memberArgs, model.NewID(), s.channel, id, now, now)
			if i%2 == 0 {
				inWorkspace = append(inWorkspace, "(?, ?, ?, 'user', ?)")
				workspaceArgs = append(workspaceArgs, model.NewID(), id, s.ws, now)
			}
		}

		if _, err := s.db.Exec("INSERT INTO users (id, email, role, password, auth_service, username, name, lastname, timezone, mfa_active, mfa_secret, created_at, updated_at, deactivated_at, auth_data) VALUES "+strings.Join(users, ", "), userArgs...); err != nil {
			s.t.Fatal(err)
		}

		if _, err := s.db.Exec("INSERT INTO channel_members (id, channel_id, user_id, role, notify_props, msg_count, mention_count, last_viewed_at, updated_at, date_joined) VALUES "+strings.Join(members, ", "), memberArgs...); err != nil {
			s.t.Fatal(err)
		}

		if _, err := s.db.Exec("INSERT INTO workspace_members (id, user_id, workspace_id, role, date_joined) VALUES "+strings.Join(inWorkspace, ", "), workspaceArgs...); err != nil {
			s.t.Fatal(err)
		}
	}

	return ids
}

func (s *automationScene) tableName(tableID string) string {
	s.t.Helper()

	name, err := s.a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		s.t.Fatal(err)
	}

	return name
}
