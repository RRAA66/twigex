// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// publishBudget is the PERF-PLAN target for a cell edit with its live
// updates, over an order of a few lines.
const publishBudget = 300 * time.Millisecond

// A cell edit must stay within its budget while many members are online, half
// of them under a role that hides a field and limits their rows, so each gets
// a copy of their own. It is skipped unless TWIGEX_PERF=1.
func TestAnEditStaysFastWithManyMembersOnline(t *testing.T) {
	if os.Getenv("TWIGEX_PERF") != "1" {
		t.Skip("TWIGEX_PERF=1 is not set")
	}

	const online = 50

	s := newRealtimeScene(t, 2, 3, true)
	hub := s.a.Server.NotificationHub
	for i := range online {
		role, name := "clerk", fmt.Sprintf("clerk%d", i)
		if i%2 == 1 {
			role, name = "user", fmt.Sprintf("viewer%d", i)
		}

		user := createRealUser(t, s.a, name, model.SystemUserRoleId)
		s.addMember(user, role)
		hub.clients[&Client{hub: hub, user: user.ID, send: make(chan []byte, 100000)}] = true
	}

	s.a.publishes = newPublishQueue()

	var took []time.Duration
	for i := range perfRuns + 1 {
		queriesBefore := s.questions()
		started := time.Now()
		s.set(s.boss, s.lines, s.lineIDs[0], s.qty, fmt.Sprint(3+i))
		took = append(took, time.Since(started))
		s.a.publishes.wait()
		t.Logf("edit %d: %v, sent to all by %v, %d queries", i, took[i], time.Since(started), s.questions()-queriesBefore)
	}

	slices.Sort(took[1:])
	median := took[1:][perfRuns/2]
	t.Logf("cell edit with %d members online: median %v", online, median)
	if median > publishBudget {
		t.Errorf("cell edit with %d members online took %v, budget %v", online, median, publishBudget)
	}
}

// questions is how many statements the database server has run so far.
func (s *realtimeScene) questions() int {
	s.t.Helper()

	var name string
	var count int
	if err := s.db.QueryRow("SHOW GLOBAL STATUS LIKE 'Questions'").Scan(&name, &count); err != nil {
		s.t.Fatalf("questions: %v", err)
	}

	return count
}
