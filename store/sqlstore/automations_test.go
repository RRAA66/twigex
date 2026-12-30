// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

func setupAutomations(t *testing.T) (*workspaceRepository, *automationRepository) {
	t.Helper()
	requireDB(t)
	cleanTables(t, "workspace_tables", "workspace_automations", "workspace_automation_events", "workspace_automation_runs")

	createDynamicTable(t, "zz_support", createTaskTable)
	mustExec(t, "ALTER TABLE zz_support ADD COLUMN priority TEXT NULL, ADD COLUMN note TEXT NULL")
	mustExec(t, `INSERT INTO workspace_tables
		(id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t-sup', 'ws', 'zz_support', 'Support', 0, 0, '', 0, '', '', 0)`)

	return &workspaceRepository{Db: testDB}, NewAutomationRepository(testDB)
}

func addAutomation(t *testing.T, r *automationRepository, trigger string, cfg any, state string) *model.Automation {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	a := &model.Automation{
		ID: model.NewID(), WorkspaceID: "ws", ScopeType: model.AutomationScopeTable, ScopeID: "t-sup", Name: "auto",
		State: state, TriggerType: trigger, TriggerConfig: raw, OwnerID: "u1", CreatedBy: "u1", UpdatedBy: "u1",
		Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: json.RawMessage(`{}`)}},
	}

	if err := r.Create(context.Background(), a); err != nil {
		t.Fatal(err)
	}

	return a
}

func events(t *testing.T) []model.AutomationEvent {
	t.Helper()
	rows, err := testDB.Query(`SELECT ` + eventColumns + ` FROM workspace_automation_events ORDER BY created_at, kind`)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	var list []model.AutomationEvent
	for rows.Next() {
		e, err := scanEvent(rows.Scan)
		if err != nil {
			t.Fatal(err)
		}

		list = append(list, *e)
	}

	return list
}

func createSupport(t *testing.T, w *workspaceRepository, ctx context.Context, id, priority string) {
	t.Helper()
	if _, err := w.CreateTask(ctx, "ws", "t-sup", "Ticket "+id, "u1", "", id, 1, map[string]any{"priority": priority}); err != nil {
		t.Fatalf("create %s: %v", id, err)
	}
}

func setPriority(t *testing.T, w *workspaceRepository, id, priority string) {
	t.Helper()
	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-sup", id, "priority", priority, priority, true, false, false, model.RowWriteGuard{}, "u1"); err != nil {
		t.Fatalf("update %s: %v", id, err)
	}
}

func TestASaveWritesAnAutomationEventOnlyForATableWithOneOn(t *testing.T) {
	w, r := setupAutomations(t)
	ctx := context.Background()

	createSupport(t, w, ctx, "r1", "High")
	if got := events(t); len(got) != 0 {
		t.Fatalf("events without an automation: %d, want 0", len(got))
	}

	draft := addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateDraft)
	createSupport(t, w, ctx, "r2", "High")
	if got := events(t); len(got) != 0 {
		t.Fatalf("events with a draft automation: %d, want 0", len(got))
	}

	if err := r.SetState(ctx, draft.ID, model.AutomationStateOn, "", "u1"); err != nil {
		t.Fatal(err)
	}

	createSupport(t, w, ctx, "r3", "Low")
	got := events(t)
	if len(got) != 1 || got[0].Kind != model.AutomationEventRowCreated || len(got[0].RowIDs) != 1 || got[0].RowIDs[0] != "r3" {
		t.Fatalf("events after a create with the automation on: %+v", got)
	}

	if got[0].ActorID != "u1" || got[0].WorkspaceID != "ws" || got[0].Status != model.AutomationEventPending {
		t.Errorf("event %+v, want actor u1, workspace ws, pending", got[0])
	}
}

func TestAnUpdateEventKeepsOnlyTheWatchedFieldThatChanged(t *testing.T) {
	w, r := setupAutomations(t)
	ctx := context.Background()
	createSupport(t, w, ctx, "r1", "Low")

	addAutomation(t, r, model.AutomationTriggerFieldChanged, model.AutomationFieldChange{Field: "priority", To: []string{"High"}}, model.AutomationStateOn)

	if _, err := w.UpdateTaskTx(ctx, "ws", "t-sup", "r1", "note", "x", "x", true, false, false, model.RowWriteGuard{}, "u1"); err != nil {
		t.Fatal(err)
	}

	setPriority(t, w, "r1", "Low")
	if got := events(t); len(got) != 0 {
		t.Fatalf("events after an unwatched field and an unchanged value: %+v", got)
	}

	setPriority(t, w, "r1", "High")
	got := events(t)
	if len(got) != 1 || got[0].Kind != model.AutomationEventRowUpdated {
		t.Fatalf("events after the watched field changed: %+v", got)
	}

	change := got[0].Changes["r1"]["priority"]
	if change.Old != "Low" || change.New != "High" {
		t.Errorf("change %+v, want Low -> High", change)
	}
}

func TestARolledBackSaveWritesNoAutomationEvent(t *testing.T) {
	w, r := setupAutomations(t)
	ctx := context.Background()
	addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateOn)

	tx, err := testDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	d := w.newDocSave()
	if err := d.add(ctx, tx, "t-sup", "r9"); err != nil {
		t.Fatal(err)
	}

	if err := d.finishTx(ctx, tx); err != nil {
		t.Fatal(err)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	if got := events(t); len(got) != 0 {
		t.Fatalf("events after a rollback: %d, want 0", len(got))
	}
}

func TestOneSaveOfManyRowsIsOneEvent(t *testing.T) {
	w, r := setupAutomations(t)
	ctx := context.Background()
	addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateOn)

	tx, err := testDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	d := w.newDocSave()
	for _, id := range []string{"a", "b", "c"} {
		if err := d.add(ctx, tx, "t-sup", id); err != nil {
			t.Fatal(err)
		}
	}

	if err := d.finishTx(ctx, tx); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if got := events(t); len(got) != 1 || len(got[0].RowIDs) != 3 {
		t.Fatalf("events of a 3-row save: %+v, want one with 3 rows", got)
	}
}

func TestASaveByAnAutomationCarriesItsRunAndDepth(t *testing.T) {
	w, r := setupAutomations(t)
	addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateOn)

	ctx := model.WithAutomationOrigin(context.Background(), model.AutomationOrigin{RunID: "run-1", Depth: 2})
	createSupport(t, w, ctx, "r1", "High")

	got := events(t)
	if len(got) != 1 || got[0].OriginRunID != "run-1" || got[0].Depth != 2 {
		t.Fatalf("event %+v, want origin run-1 at depth 2", got)
	}
}

func TestTwoClaimersNeverTakeTheSameEvent(t *testing.T) {
	w, r := setupAutomations(t)
	ctx := context.Background()
	addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateOn)
	for _, id := range []string{"r1", "r2", "r3", "r4", "r5", "r6"} {
		createSupport(t, w, ctx, id, "High")
	}

	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for _, by := range []string{"s1", "s2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				e, err := r.ClaimEvent(ctx, by)
				if err != nil {
					t.Error(err)
					return
				}

				if e == nil {
					return
				}

				mu.Lock()
				seen[e.ID]++
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	if len(seen) != 6 {
		t.Fatalf("claimed %d events, want 6", len(seen))
	}

	for id, n := range seen {
		if n != 1 {
			t.Errorf("event %s claimed %d times", id, n)
		}
	}
}

func TestARunIsQueuedOncePerAutomationEventAndRow(t *testing.T) {
	_, r := setupAutomations(t)
	ctx := context.Background()
	a := addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateOn)

	run := func() model.AutomationRun {
		return model.AutomationRun{ID: model.NewID(), AutomationID: a.ID, WorkspaceID: "ws", EventID: "e1", RowID: "r1",
			RowIDs: []string{"r1"}, RowsCount: 1, Status: model.AutomationRunQueued}
	}

	if err := r.FinishEvent(ctx, "e1", []model.AutomationRun{run()}); err != nil {
		t.Fatal(err)
	}

	if err := r.FinishEvent(ctx, "e1", []model.AutomationRun{run()}); err != nil {
		t.Fatal(err)
	}

	list, err := r.ListRuns(ctx, a.ID, "", 0, 10)
	if err != nil {
		t.Fatal(err)
	}

	if list.Total != 1 {
		t.Fatalf("runs for the same event and row: %d, want 1", list.Total)
	}
}

func TestWorkAStoppedServerLeftIsQueuedAgain(t *testing.T) {
	w, r := setupAutomations(t)
	ctx := context.Background()
	a := addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateOn)
	createSupport(t, w, ctx, "r1", "High")

	claimed, err := r.ClaimEvent(ctx, "dead-server")
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %v", claimed, err)
	}

	if again, _ := r.ClaimEvent(ctx, "other"); again != nil {
		t.Fatal("a claimed event was claimed again before it was stale")
	}

	if err := r.Requeue(ctx, time.Now().Add(time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}

	again, err := r.ClaimEvent(ctx, "other")
	if err != nil || again == nil || again.ID != claimed.ID {
		t.Fatalf("after requeue claimed %+v (%v), want event %s", again, err, claimed.ID)
	}

	err = r.FinishEvent(ctx, again.ID, []model.AutomationRun{{ID: "run-1", AutomationID: a.ID, WorkspaceID: "ws", EventID: again.ID,
		RowID: "r1", RowIDs: []string{"r1"}, RowsCount: 1, Status: model.AutomationRunQueued}})
	if err != nil {
		t.Fatal(err)
	}

	run, err := r.ClaimRun(ctx, time.Now().Unix())
	if err != nil || run == nil || run.Attempt != 1 {
		t.Fatalf("claim run: %+v %v", run, err)
	}

	if err := r.Requeue(ctx, time.Now().Add(time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}

	run, err = r.ClaimRun(ctx, time.Now().Unix())
	if err != nil || run == nil || run.ID != "run-1" || run.Attempt != 2 {
		t.Fatalf("run after requeue: %+v %v, want run-1 on attempt 2", run, err)
	}
}

func TestCleanupKeepsRecentAndFailedRuns(t *testing.T) {
	_, r := setupAutomations(t)
	ctx := context.Background()
	now := time.Now().Unix()
	day := int64(24 * 60 * 60)

	insert := func(id, status string, age int64) {
		mustExec(t, `INSERT INTO workspace_automation_runs (id, automation_id, workspace_id, automation_version, event_id, row_id, status, created_at)
			VALUES (?, 'a', 'ws', 1, ?, 'r', ?, ?)`, id, id, status, now-age*day)
	}

	insert("new-done", model.AutomationRunDone, 1)
	insert("old-done", model.AutomationRunDone, 31)
	insert("old-failed", model.AutomationRunFailed, 31)
	insert("ancient-failed", model.AutomationRunFailed, 91)
	insert("new-queued", model.AutomationRunQueued, 1)
	insert("old-queued", model.AutomationRunQueued, 31)
	insert("old-skipped", model.AutomationRunSkipped, 31)

	if err := r.Cleanup(ctx, now, 30, 90); err != nil {
		t.Fatal(err)
	}

	list, err := r.ListRuns(ctx, "a", "", 0, 10)
	if err != nil {
		t.Fatal(err)
	}

	kept := map[string]bool{}
	for _, run := range list.Items {
		kept[run.ID] = true
	}

	if !kept["new-done"] || kept["old-done"] || !kept["old-failed"] || kept["ancient-failed"] ||
		!kept["new-queued"] || kept["old-queued"] || kept["old-skipped"] {
		t.Errorf("kept %v, want new-done, old-failed and new-queued only", kept)
	}
}

func TestCountQueuedCountsOnlyQueuedRunsUpToTheLimit(t *testing.T) {
	_, r := setupAutomations(t)
	now := time.Now().Unix()
	for i := range 5 {
		mustExec(t, `INSERT INTO workspace_automation_runs (id, automation_id, workspace_id, automation_version, event_id, row_id, status, created_at)
			VALUES (?, 'a', 'ws', 1, ?, 'r', ?, ?)`, fmt.Sprint("q", i), fmt.Sprint("e", i), model.AutomationRunQueued, now)
	}

	mustExec(t, `INSERT INTO workspace_automation_runs (id, automation_id, workspace_id, automation_version, event_id, row_id, status, created_at)
		VALUES ('d', 'a', 'ws', 1, 'ed', 'r', ?, ?), ('other', 'b', 'ws', 1, 'eo', 'r', ?, ?)`,
		model.AutomationRunDone, now, model.AutomationRunQueued, now)

	for limit, want := range map[int]int{3: 3, 10: 5} {
		n, err := r.CountQueued(context.Background(), "a", limit)
		if err != nil || n != want {
			t.Errorf("limit %d: %d %v, want %d", limit, n, err, want)
		}
	}
}

func TestManageAutomationsIsGivenToEveryAdminRoleOnce(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_roles")

	for _, r := range []struct {
		id, name    string
		permissions sql.NullString
	}{
		{"r-admin", "admin", sql.NullString{String: "views_grid update_workspace", Valid: true}},
		{"r-null", "admin", sql.NullString{}},
		{"r-has", "admin", sql.NullString{String: "manage_automations views_grid", Valid: true}},
		{"r-user", "user", sql.NullString{String: "views_grid", Valid: true}},
	} {
		mustExec(t, `INSERT INTO workspace_roles (id, workspace_id, name, permissions) VALUES (?, 'w1', ?, ?)`, r.id, r.name, r.permissions)
	}

	runMigrationFile(t, "122_add_manage_automations.up.sql")
	runMigrationFile(t, "122_add_manage_automations.up.sql")

	for id, want := range map[string]string{
		"r-admin": "views_grid update_workspace manage_automations",
		"r-null":  "manage_automations",
		"r-has":   "manage_automations views_grid",
		"r-user":  "views_grid",
	} {
		var got sql.NullString
		if err := testDB.QueryRow("SELECT permissions FROM workspace_roles WHERE id = ?", id).Scan(&got); err != nil {
			t.Fatalf("read %s: %v", id, err)
		}

		if got.String != want {
			t.Errorf("%s permissions = %q, want %q", id, got.String, want)
		}
	}
}

func TestCleanupKeepsTheNewestThousandDoneRunsOfAnAutomationAndItsFailedOnes(t *testing.T) {
	_, r := setupAutomations(t)
	ctx := context.Background()
	now := time.Now().Unix()
	extra := 5

	var values []string
	var args []any
	for i := range model.AutomationKeepRuns + extra {
		status := model.AutomationRunDone
		if i%2 == 1 {
			status = model.AutomationRunSkipped
		}

		values = append(values, "(?, 'a', 'ws', 1, ?, 'r', ?, ?)")
		args = append(args, fmt.Sprintf("run-%04d", i), fmt.Sprintf("e-%04d", i), status, now-int64(model.AutomationKeepRuns+extra-i))
	}

	mustExec(t, `INSERT INTO workspace_automation_runs (id, automation_id, workspace_id, automation_version, event_id, row_id, status, created_at)
		VALUES `+strings.Join(values, ", "), args...)
	mustExec(t, `INSERT INTO workspace_automation_runs (id, automation_id, workspace_id, automation_version, event_id, row_id, status, created_at)
		VALUES ('old-failed', 'a', 'ws', 1, 'f', 'r', ?, ?), ('other', 'b', 'ws', 1, 'o', 'r', ?, ?)`,
		model.AutomationRunFailed, now-5000, model.AutomationRunDone, now-5000)

	if err := r.Cleanup(ctx, now, 30, 90); err != nil {
		t.Fatal(err)
	}

	count := func(where string, args ...any) int {
		var n int
		if err := testDB.QueryRow(`SELECT COUNT(*) FROM workspace_automation_runs WHERE `+where, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}

		return n
	}

	if n := count(`automation_id = 'a' AND status IN (?, ?)`, model.AutomationRunDone, model.AutomationRunSkipped); n != model.AutomationKeepRuns {
		t.Errorf("%d done and skipped runs kept, want %d", n, model.AutomationKeepRuns)
	}

	if n := count(`id IN ('run-0000', 'run-0004')`); n != 0 {
		t.Errorf("%d of the oldest runs kept, want none", n)
	}

	if n := count(`id IN ('run-0005', 'old-failed', 'other')`); n != 3 {
		t.Errorf("%d of the newest kept run, the failed run and another automation's run, want 3", n)
	}
}

func TestARunQueuedAgainIsNotSavedByTheWorkerThatLostIt(t *testing.T) {
	_, r := setupAutomations(t)
	ctx := context.Background()
	now := time.Now().Unix()
	mustExec(t, `INSERT INTO workspace_automation_runs (id, automation_id, workspace_id, automation_version, event_id, row_id, status, next_at, created_at)
		VALUES ('run-1', 'a', 'ws', 1, 'e', 'r', ?, ?, ?)`, model.AutomationRunQueued, now, now)

	first, err := r.ClaimRun(ctx, now)
	if err != nil || first == nil {
		t.Fatalf("claim: %+v %v", first, err)
	}

	mustExec(t, `UPDATE workspace_automation_runs SET started_at = started_at - 600 WHERE id = 'run-1'`)
	lease := first.StartedAt - 600
	if err := r.Requeue(ctx, now-300); err != nil {
		t.Fatal(err)
	}

	second, err := r.ClaimRun(ctx, now)
	if err != nil || second == nil {
		t.Fatalf("claim again: %+v %v", second, err)
	}

	first.Status, first.StartedAt = model.AutomationRunDone, lease
	if held, err := r.SaveRun(ctx, first, lease); err != nil || held {
		t.Errorf("the first worker's save: held %v, %v; want refused", held, err)
	}

	second.Status = model.AutomationRunDone
	if held, err := r.SaveRun(ctx, second, second.StartedAt); err != nil || !held {
		t.Errorf("the second worker's save: held %v, %v; want saved", held, err)
	}

	if got, _ := r.GetRun(ctx, "run-1"); got == nil || got.Status != model.AutomationRunDone || got.Attempt != 2 {
		t.Errorf("run %+v, want done on the second attempt", got)
	}
}

func TestAnUpdateSavesTheDefinitionWithItsOwnerButNotItsState(t *testing.T) {
	_, r := setupAutomations(t)
	ctx := context.Background()
	a := addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStatePaused)

	edited := *a
	edited.Name, edited.OwnerID, edited.State, edited.UpdatedBy = "edited", "u2", model.AutomationStateOn, "u2"
	if err := r.Update(ctx, &edited); err != nil {
		t.Fatal(err)
	}

	got, err := r.Get(ctx, "ws", a.ID)
	if err != nil || got == nil {
		t.Fatalf("get: %+v %v", got, err)
	}

	if got.Name != "edited" || got.OwnerID != "u2" || got.State != model.AutomationStatePaused {
		t.Errorf("saved %q owned by %s in state %s, want the new name and owner and the state kept", got.Name, got.OwnerID, got.State)
	}
}

func TestTheAutomationListNamesATableByItsDisplayNameAndADeletedOneAsDeleted(t *testing.T) {
	_, r := setupAutomations(t)
	mustExec(t, `INSERT INTO workspace_tables
		(id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t-null', 'ws', 'pZSx_tnull', NULL, 0, 0, '', 0, '', '', 0),
		       ('t-blank', 'ws', 'pZSx_tblank', '', 0, 0, '', 0, '', '', 0),
		       ('t-gone', 'ws', 'pZSx_tgone', 'Gone', 0, 0, '', 0, '', '', 5)`)

	ids := map[string]string{}
	for _, scope := range []string{"t-sup", "t-null", "t-blank", "t-gone", "t-missing"} {
		a := addAutomation(t, r, model.AutomationTriggerRowCreated, map[string]any{}, model.AutomationStateDraft)
		mustExec(t, "UPDATE workspace_automations SET scope_id = ? WHERE id = ?", scope, a.ID)
		ids[a.ID] = scope
	}

	list, err := r.List(context.Background(), "ws", "", nil, 0, 50)
	if err != nil {
		t.Fatal(err)
	}

	type shown struct {
		name    string
		deleted bool
	}
	want := map[string]shown{
		"t-sup":     {"Support", false},
		"t-null":    {"", false},
		"t-blank":   {"", false},
		"t-gone":    {"", true},
		"t-missing": {"", true},
	}

	if len(list.Items) != len(want) {
		t.Fatalf("listed %d automations, want %d", len(list.Items), len(want))
	}

	for _, a := range list.Items {
		scope := ids[a.ID]
		if got := (shown{a.TableName, a.TableDeleted}); got != want[scope] {
			t.Errorf("table %s: listed as %+v, want %+v", scope, got, want[scope])
		}
	}
}
