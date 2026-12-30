// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
)

type automationRepository struct {
	Db *sql.DB
}

func NewAutomationRepository(db *sql.DB) *automationRepository {
	return &automationRepository{Db: db}
}

const automationColumns = `a.id, a.workspace_id, a.scope_type, a.scope_id, a.name, a.state, a.trigger_type,
	COALESCE(a.trigger_config, '{}'), COALESCE(a.conditions, '{}'), COALESCE(a.actions, '[]'), a.owner_id, a.version,
	a.failures_in_row, a.paused_reason, a.created_by, a.updated_by, a.created_at, a.updated_at`

func scanAutomation(scan func(...any) error, extra ...any) (*model.Automation, error) {
	var a model.Automation
	var trigger, conditions, actions string
	dest := []any{&a.ID, &a.WorkspaceID, &a.ScopeType, &a.ScopeID, &a.Name, &a.State, &a.TriggerType,
		&trigger, &conditions, &actions, &a.OwnerID, &a.Version,
		&a.FailuresInRow, &a.PausedReason, &a.CreatedBy, &a.UpdatedBy, &a.CreatedAt, &a.UpdatedAt}

	if err := scan(append(dest, extra...)...); err != nil {
		return nil, err
	}

	a.TriggerConfig = json.RawMessage(trigger)
	if err := json.Unmarshal([]byte(conditions), &a.Conditions); err != nil {
		return nil, err
	}

	if err := json.Unmarshal([]byte(actions), &a.Actions); err != nil {
		return nil, err
	}

	return &a, nil
}

func automationJSON(a *model.Automation) (trigger, conditions, actions []byte, err error) {
	trigger = a.TriggerConfig
	if len(trigger) == 0 {
		trigger = []byte("{}")
	}

	if conditions, err = json.Marshal(a.Conditions); err != nil {
		return nil, nil, nil, err
	}

	actions, err = json.Marshal(a.Actions)
	return trigger, conditions, actions, err
}

func (r *automationRepository) Create(ctx context.Context, a *model.Automation) error {
	trigger, conditions, actions, err := automationJSON(a)
	if err != nil {
		return err
	}

	_, err = r.Db.ExecContext(ctx, `INSERT INTO workspace_automations
		(id, workspace_id, scope_type, scope_id, name, state, trigger_type, trigger_config, conditions, actions,
		owner_id, version, created_by, updated_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`,
		a.ID, a.WorkspaceID, a.ScopeType, a.ScopeID, a.Name, a.State, a.TriggerType, trigger, conditions, actions,
		a.OwnerID, a.CreatedBy, a.UpdatedBy, a.CreatedAt, a.UpdatedAt)

	return err
}

// Update saves an automation's definition with its owner in one
// statement, so no run sees the one without the other; one that is on gets
// a new version, which its later runs record.
func (r *automationRepository) Update(ctx context.Context, a *model.Automation) error {
	trigger, conditions, actions, err := automationJSON(a)
	if err != nil {
		return err
	}

	_, err = r.Db.ExecContext(ctx, `UPDATE workspace_automations SET scope_type = ?, scope_id = ?, name = ?,
		trigger_type = ?, trigger_config = ?, conditions = ?, actions = ?, owner_id = ?, updated_by = ?, updated_at = ?,
		version = version + IF(state = ?, 1, 0)
		WHERE id = ? AND workspace_id = ? AND deleted_at = 0`,
		a.ScopeType, a.ScopeID, a.Name, a.TriggerType, trigger, conditions, actions, a.OwnerID, a.UpdatedBy, a.UpdatedAt,
		model.AutomationStateOn, a.ID, a.WorkspaceID)

	return err
}

func (r *automationRepository) Get(ctx context.Context, workspaceID, id string) (*model.Automation, error) {
	row := r.Db.QueryRowContext(ctx, `SELECT `+automationColumns+` FROM workspace_automations a
		WHERE a.id = ? AND a.workspace_id = ? AND a.deleted_at = 0`, id, workspaceID)

	a, err := scanAutomation(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return a, err
}

// List gives a page of a workspace's automations, of one table when
// tableID is set and of none of hiddenTables, with their table, owner and
// last day of runs.
func (r *automationRepository) List(ctx context.Context, workspaceID, tableID string, hiddenTables []string, offset, limit int) (*model.AutomationList, error) {
	where := `a.workspace_id = ? AND a.deleted_at = 0`
	args := []any{workspaceID}
	if tableID != "" {
		where += ` AND a.scope_type = ? AND a.scope_id = ?`
		args = append(args, model.AutomationScopeTable, tableID)
	}

	if len(hiddenTables) > 0 {
		where += ` AND a.scope_id NOT IN (` + sqlPlaceholders(len(hiddenTables)) + `)`
		args = append(args, toInterfaceSlice(hiddenTables)...)
	}

	list := &model.AutomationList{Items: []model.Automation{}}
	if err := r.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_automations a WHERE `+where, args...).Scan(&list.Total); err != nil {
		return nil, err
	}

	day := time.Now().Add(-24 * time.Hour).Unix()
	rows, err := r.Db.QueryContext(ctx, `SELECT `+automationColumns+`,
		COALESCE(IF(t.deleted_at = 0, NULLIF(TRIM(t.display_name), ''), NULL), ''),
		(a.scope_type = 'table' AND (t.id IS NULL OR t.deleted_at <> 0)),
		COALESCE(TRIM(CONCAT(u.name, ' ', u.lastname)), ''),
		COALESCE((SELECT x.status FROM workspace_automation_runs x WHERE x.automation_id = a.id ORDER BY x.created_at DESC LIMIT 1), ''),
		COALESCE((SELECT MAX(x.created_at) FROM workspace_automation_runs x WHERE x.automation_id = a.id), 0),
		(SELECT COUNT(*) FROM workspace_automation_runs x WHERE x.automation_id = a.id AND x.created_at >= ? AND x.status <> ?),
		(SELECT COUNT(*) FROM workspace_automation_runs x WHERE x.automation_id = a.id AND x.created_at >= ? AND x.status = ?),
		(SELECT COUNT(*) FROM workspace_automation_runs x WHERE x.automation_id = a.id AND x.created_at >= ? AND x.status = ?)
		FROM workspace_automations a
		LEFT JOIN workspace_tables t ON a.scope_type = 'table' AND t.id = a.scope_id
		LEFT JOIN users u ON u.id = a.owner_id
		WHERE `+where+` ORDER BY a.created_at DESC, a.id LIMIT ? OFFSET ?`,
		append([]any{day, model.AutomationRunTest, day, model.AutomationRunFailed, day, model.AutomationRunSkipped}, append(args, limit, offset)...)...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	for rows.Next() {
		var table, owner, last string
		var tableDeleted bool
		var lastAt int64
		var runs, failed, skipped int
		a, err := scanAutomation(rows.Scan, &table, &tableDeleted, &owner, &last, &lastAt, &runs, &failed, &skipped)
		if err != nil {
			return nil, err
		}

		a.TableName, a.TableDeleted = table, tableDeleted
		a.OwnerName, a.LastRunStatus, a.LastRunAt = owner, last, lastAt
		a.Runs24h, a.Failed24h, a.Skipped24h = runs, failed, skipped
		list.Items = append(list.Items, *a)
	}

	return list, rows.Err()
}

func (r *automationRepository) SetState(ctx context.Context, id, state, reason, by string) error {
	_, err := r.Db.ExecContext(ctx, `UPDATE workspace_automations SET state = ?, paused_reason = ?, failures_in_row = 0,
		updated_by = ?, updated_at = ? WHERE id = ? AND deleted_at = 0`, state, reason, by, time.Now().Unix(), id)

	return err
}

// PauseIfOn pauses an automation that is on, with the reason, and answers
// whether it did, so of servers that find the same fault one acts on it.
func (r *automationRepository) PauseIfOn(ctx context.Context, id, reason string) (bool, error) {
	res, err := r.Db.ExecContext(ctx, `UPDATE workspace_automations SET state = ?, paused_reason = ?, failures_in_row = 0,
		updated_at = ? WHERE id = ? AND state = ? AND deleted_at = 0`,
		model.AutomationStatePaused, reason, time.Now().Unix(), id, model.AutomationStateOn)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()
	return n > 0, err
}

// TableAlive answers whether the table is in the workspace and not
// deleted.
func (r *automationRepository) TableAlive(ctx context.Context, workspaceID, tableID string) (bool, error) {
	var n int
	err := r.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_tables
		WHERE id = ? AND workspace_id = ? AND (deleted_at IS NULL OR deleted_at = 0)`, tableID, workspaceID).Scan(&n)

	return n > 0, err
}

func (r *automationRepository) RowsCreatedSince(ctx context.Context, tableID string, since int64) (int, error) {
	var name string
	if err := r.Db.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&name); err != nil {
		return 0, err
	}

	if err := checkIdents(name); err != nil {
		return 0, err
	}

	var n int
	err := r.Db.QueryRowContext(ctx, "SELECT COUNT(*) FROM `"+name+"` WHERE created_at >= ?", since).Scan(&n)
	return n, err
}

// SetOwner makes a user the owner of an automation, which its later runs
// post as.
func (r *automationRepository) SetOwner(ctx context.Context, id, ownerID, by string) error {
	_, err := r.Db.ExecContext(ctx, `UPDATE workspace_automations SET owner_id = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND deleted_at = 0`, ownerID, by, time.Now().Unix(), id)

	return err
}

// ListOn gives every automation that is on, of all workspaces.
func (r *automationRepository) ListOn(ctx context.Context) ([]model.Automation, error) {
	rows, err := r.Db.QueryContext(ctx, `SELECT `+automationColumns+` FROM workspace_automations a
		WHERE a.state = ? AND a.deleted_at = 0 ORDER BY a.id`, model.AutomationStateOn)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var list []model.Automation
	for rows.Next() {
		a, err := scanAutomation(rows.Scan)
		if err != nil {
			return nil, err
		}

		list = append(list, *a)
	}

	return list, rows.Err()
}

// AddActivity keeps an entry of an automation's Changes log in the
// activity table, under the automation and its workspace.
func (r *automationRepository) AddActivity(ctx context.Context, workspaceID, automationID, action, by string, details map[string]string) error {
	params, err := json.Marshal(details)
	if err != nil {
		return err
	}

	_, err = r.Db.ExecContext(ctx, `INSERT INTO activity (id, app, type, user_id, affected_user, item_id, parent_id, parameters, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		model.NewID(), model.AppProjects, "automation_"+action, by, by, automationID, workspaceID, params, time.Now().Unix())

	return err
}

func (r *automationRepository) ListActivity(ctx context.Context, workspaceID, automationID string, offset, limit int) (*model.AutomationActivityList, error) {
	where := `a.item_id = ? AND a.parent_id = ? AND a.app = ? AND a.type LIKE 'automation\_%'`
	args := []any{automationID, workspaceID, model.AppProjects}

	list := &model.AutomationActivityList{Items: []model.AutomationActivity{}}
	if err := r.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity a WHERE `+where, args...).Scan(&list.Total); err != nil {
		return nil, err
	}

	rows, err := r.Db.QueryContext(ctx, `SELECT a.id, a.type, a.user_id, COALESCE(TRIM(CONCAT(u.name, ' ', u.lastname)), ''),
		COALESCE(a.parameters, '{}'), a.created_at
		FROM activity a LEFT JOIN users u ON u.id = a.user_id
		WHERE `+where+` ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	for rows.Next() {
		var e model.AutomationActivity
		var kind, params string
		if err := rows.Scan(&e.ID, &kind, &e.UserID, &e.UserName, &params, &e.CreatedAt); err != nil {
			return nil, err
		}

		e.Action = strings.TrimPrefix(kind, "automation_")
		if err := json.Unmarshal([]byte(params), &e.Details); err != nil {
			e.Details = map[string]string{}
		}

		list.Items = append(list.Items, e)
	}

	return list, rows.Err()
}

func (r *automationRepository) Delete(ctx context.Context, id, by string) error {
	now := time.Now().Unix()
	_, err := r.Db.ExecContext(ctx, `UPDATE workspace_automations SET deleted_at = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND deleted_at = 0`, now, by, now, id)

	return err
}

// CountFailure counts a failed run of an automation, or resets the count
// after one that went through, and gives the failures in a row.
func (r *automationRepository) CountFailure(ctx context.Context, id string, failed bool) (int, error) {
	set := `failures_in_row = 0`
	if failed {
		set = `failures_in_row = failures_in_row + 1`
	}

	if _, err := r.Db.ExecContext(ctx, `UPDATE workspace_automations SET `+set+` WHERE id = ?`, id); err != nil {
		return 0, err
	}

	var n int
	err := r.Db.QueryRowContext(ctx, `SELECT failures_in_row FROM workspace_automations WHERE id = ?`, id).Scan(&n)
	return n, err
}

func (r *automationRepository) ActiveForTable(ctx context.Context, tableID string) ([]model.Automation, error) {
	rows, err := r.Db.QueryContext(ctx, `SELECT `+automationColumns+` FROM workspace_automations a
		WHERE a.scope_type = ? AND a.scope_id = ? AND a.state = ? AND a.deleted_at = 0 ORDER BY a.created_at, a.id`,
		model.AutomationScopeTable, tableID, model.AutomationStateOn)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var list []model.Automation
	for rows.Next() {
		a, err := scanAutomation(rows.Scan)
		if err != nil {
			return nil, err
		}

		list = append(list, *a)
	}

	return list, rows.Err()
}

const eventColumns = `id, workspace_id, table_id, kind, COALESCE(row_ids, '[]'), COALESCE(changes, '{}'), actor_id,
	origin_run_id, depth, status, created_at`

func scanEvent(scan func(...any) error) (*model.AutomationEvent, error) {
	var e model.AutomationEvent
	var ids, changes string
	if err := scan(&e.ID, &e.WorkspaceID, &e.TableID, &e.Kind, &ids, &changes, &e.ActorID,
		&e.OriginRunID, &e.Depth, &e.Status, &e.CreatedAt); err != nil {
		return nil, err
	}

	if err := json.Unmarshal([]byte(ids), &e.RowIDs); err != nil {
		return nil, err
	}

	if err := json.Unmarshal([]byte(changes), &e.Changes); err != nil {
		return nil, err
	}

	return &e, nil
}

// ClaimEvent takes the oldest pending event for by; servers that claim at
// the same time each get another one.
func (r *automationRepository) ClaimEvent(ctx context.Context, by string) (*model.AutomationEvent, error) {
	tx, err := r.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, `SELECT `+eventColumns+` FROM workspace_automation_events
		WHERE status = ? ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED`, model.AutomationEventPending)

	e, err := scanEvent(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	_, err = tx.ExecContext(ctx, `UPDATE workspace_automation_events SET status = ?, claimed_by = ?, claimed_at = ? WHERE id = ?`,
		model.AutomationEventClaimed, by, time.Now().Unix(), e.ID)
	if err != nil {
		return nil, err
	}

	e.Status = model.AutomationEventClaimed
	return e, tx.Commit()
}

// FinishEvent queues an event's runs and marks it done in one
// transaction; a run that already exists for the automation, event and
// row is not queued again.
func (r *automationRepository) FinishEvent(ctx context.Context, id string, runs []model.AutomationRun) error {
	tx, err := r.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer tx.Rollback()

	for _, run := range runs {
		if err := insertRun(ctx, tx, run); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE workspace_automation_events SET status = ? WHERE id = ?`, model.AutomationEventDone, id); err != nil {
		return err
	}

	return tx.Commit()
}

func insertRun(ctx context.Context, q execer, run model.AutomationRun) error {
	ids, err := json.Marshal(run.RowIDs)
	if err != nil {
		return err
	}

	steps, err := json.Marshal(run.Steps)
	if err != nil {
		return err
	}

	_, err = q.ExecContext(ctx, `INSERT IGNORE INTO workspace_automation_runs
		(id, automation_id, workspace_id, automation_version, event_id, row_id, row_ids, rows_count, status,
		attempt, next_at, steps, error, depth, created_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.AutomationID, run.WorkspaceID, run.AutomationVersion, run.EventID, run.RowID, ids, run.RowsCount,
		run.Status, run.NextAt, steps, run.Error, run.Depth, run.CreatedAt, run.FinishedAt)

	return err
}

// AddRun records a run made outside an event, as a test.
func (r *automationRepository) AddRun(ctx context.Context, run model.AutomationRun) error {
	return insertRun(ctx, r.Db, run)
}

func (r *automationRepository) GetEvent(ctx context.Context, id string) (*model.AutomationEvent, error) {
	e, err := scanEvent(r.Db.QueryRowContext(ctx, `SELECT `+eventColumns+` FROM workspace_automation_events WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return e, err
}

const runColumns = `r.id, r.automation_id, r.workspace_id, r.automation_version, r.event_id, r.row_id,
	COALESCE(r.row_ids, '[]'), r.rows_count, r.status, r.attempt, r.next_at, COALESCE(r.steps, '[]'), COALESCE(r.error, ''),
	r.depth, r.created_at, r.started_at, r.finished_at`

func scanRun(scan func(...any) error) (*model.AutomationRun, error) {
	var run model.AutomationRun
	var ids, steps string
	if err := scan(&run.ID, &run.AutomationID, &run.WorkspaceID, &run.AutomationVersion, &run.EventID, &run.RowID,
		&ids, &run.RowsCount, &run.Status, &run.Attempt, &run.NextAt, &steps, &run.Error,
		&run.Depth, &run.CreatedAt, &run.StartedAt, &run.FinishedAt); err != nil {
		return nil, err
	}

	if err := json.Unmarshal([]byte(ids), &run.RowIDs); err != nil {
		return nil, err
	}

	if err := json.Unmarshal([]byte(steps), &run.Steps); err != nil {
		return nil, err
	}

	return &run, nil
}

// ClaimRun takes a queued run that is due, but not one whose automation is
// running on the same row already, and counts the attempt.
func (r *automationRepository) ClaimRun(ctx context.Context, now int64) (*model.AutomationRun, error) {
	tx, err := r.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, `SELECT `+runColumns+` FROM workspace_automation_runs r
		WHERE r.status = ? AND r.next_at <= ?
		AND NOT EXISTS (SELECT 1 FROM workspace_automation_runs b
			WHERE b.automation_id = r.automation_id AND b.row_id = r.row_id AND b.status = ?)
		ORDER BY r.next_at, r.created_at, r.id LIMIT 1 FOR UPDATE SKIP LOCKED`,
		model.AutomationRunQueued, now, model.AutomationRunRunning)

	run, err := scanRun(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	run.Status = model.AutomationRunRunning
	run.Attempt++
	run.StartedAt = time.Now().Unix()
	_, err = tx.ExecContext(ctx, `UPDATE workspace_automation_runs SET status = ?, attempt = ?, started_at = ? WHERE id = ?`,
		run.Status, run.Attempt, run.StartedAt, run.ID)
	if err != nil {
		return nil, err
	}

	return run, tx.Commit()
}

// SaveRun saves a run its worker claimed, which still runs since lease, and
// answers whether it did. A run another server queued again and claimed
// since then is left as that server has it.
func (r *automationRepository) SaveRun(ctx context.Context, run *model.AutomationRun, lease int64) (bool, error) {
	steps, err := json.Marshal(run.Steps)
	if err != nil {
		return false, err
	}

	res, err := r.Db.ExecContext(ctx, `UPDATE workspace_automation_runs SET status = ?, attempt = ?, next_at = ?, steps = ?,
		error = ?, finished_at = ?, started_at = ? WHERE id = ? AND status = ? AND started_at = ?`,
		run.Status, run.Attempt, run.NextAt, steps, run.Error, run.FinishedAt, run.StartedAt, run.ID, model.AutomationRunRunning, lease)
	if err != nil {
		return false, err
	}

	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return n > 0, err
	}

	var n int
	err = r.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_automation_runs WHERE id = ? AND status = ? AND attempt = ? AND started_at = ?`,
		run.ID, run.Status, run.Attempt, run.StartedAt).Scan(&n)

	return n > 0, err
}

// RetryRun queues a failed run of an automation now, for one attempt
// more, and answers whether it did; a run another click queued already is
// not queued twice. Its finish time stays, as it marks the run a retry.
func (r *automationRepository) RetryRun(ctx context.Context, automationID, runID string) (bool, error) {
	res, err := r.Db.ExecContext(ctx, `UPDATE workspace_automation_runs SET status = ?, next_at = ?
		WHERE id = ? AND automation_id = ? AND status = ?`,
		model.AutomationRunQueued, time.Now().Unix(), runID, automationID, model.AutomationRunFailed)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *automationRepository) GetRun(ctx context.Context, id string) (*model.AutomationRun, error) {
	run, err := scanRun(r.Db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM workspace_automation_runs r WHERE r.id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return run, err
}

func (r *automationRepository) ListRuns(ctx context.Context, automationID, status string, offset, limit int) (*model.AutomationRunList, error) {
	where := `r.automation_id = ?`
	args := []any{automationID}
	if status != "" {
		where += ` AND r.status = ?`
		args = append(args, status)
	}

	list := &model.AutomationRunList{Items: []model.AutomationRun{}}
	if err := r.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_automation_runs r WHERE `+where, args...).Scan(&list.Total); err != nil {
		return nil, err
	}

	rows, err := r.Db.QueryContext(ctx, `SELECT `+runColumns+` FROM workspace_automation_runs r WHERE `+where+`
		ORDER BY r.created_at DESC, r.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	for rows.Next() {
		run, err := scanRun(rows.Scan)
		if err != nil {
			return nil, err
		}

		list.Items = append(list.Items, *run)
	}

	return list, rows.Err()
}

// CountQueued counts an automation's queued runs, but no further than
// limit.
func (r *automationRepository) CountQueued(ctx context.Context, automationID string, limit int) (int, error) {
	var n int
	err := r.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM workspace_automation_runs
		WHERE automation_id = ? AND status = ? LIMIT ?) q`, automationID, model.AutomationRunQueued, limit).Scan(&n)

	return n, err
}

// ReleaseBatch merges the held events of a batch into one per table and
// kind, which keeps each row's value from before the first save and after
// the last one, and lets it be dispatched. A row whose watched values end
// as they began is left out.
func (r *automationRepository) ReleaseBatch(ctx context.Context, batchID string) error {
	tx, err := r.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}

	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT `+eventColumns+` FROM workspace_automation_events
		WHERE status = ? AND JSON_UNQUOTE(JSON_EXTRACT(source, '$.batch')) = ? ORDER BY created_at, id FOR UPDATE`,
		model.AutomationEventHeld, batchID)
	if err != nil {
		return err
	}

	var events []*model.AutomationEvent
	for rows.Next() {
		e, err := scanEvent(rows.Scan)
		if err != nil {
			rows.Close()
			return err
		}

		events = append(events, e)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	merged := map[string]*model.AutomationEvent{}
	rowsOf := map[string]map[string]bool{}
	var order []*model.AutomationEvent
	var gone []string
	for _, e := range events {
		key := e.TableID + "/" + e.Kind
		into := merged[key]
		if into == nil {
			merged[key] = e
			rowsOf[key] = map[string]bool{}
			for _, id := range e.RowIDs {
				rowsOf[key][id] = true
			}

			order = append(order, e)
			continue
		}

		mergeEvent(into, e, rowsOf[key])
		gone = append(gone, e.ID)
	}

	for _, e := range order {
		if e.Kind == model.AutomationEventRowUpdated {
			settleChanges(e)
		}

		if len(e.RowIDs) == 0 {
			gone = append(gone, e.ID)
			continue
		}

		ids, err := json.Marshal(e.RowIDs)
		if err != nil {
			return err
		}

		var changes any
		if len(e.Changes) > 0 {
			if changes, err = json.Marshal(e.Changes); err != nil {
				return err
			}
		}

		if _, err := tx.ExecContext(ctx, `UPDATE workspace_automation_events SET row_ids = ?, changes = ?, status = ? WHERE id = ?`,
			ids, changes, model.AutomationEventPending, e.ID); err != nil {
			return err
		}
	}

	for _, id := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM workspace_automation_events WHERE id = ?`, id); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func mergeEvent(into, e *model.AutomationEvent, rows map[string]bool) {
	for _, id := range e.RowIDs {
		if !rows[id] {
			rows[id] = true
			into.RowIDs = append(into.RowIDs, id)
		}
	}

	if len(e.Changes) > 0 && into.Changes == nil {
		into.Changes = map[string]map[string]model.AutomationChange{}
	}

	for id, fields := range e.Changes {
		if into.Changes[id] == nil {
			into.Changes[id] = map[string]model.AutomationChange{}
		}

		for f, change := range fields {
			if first, seen := into.Changes[id][f]; seen {
				change.Old = first.Old
			}

			into.Changes[id][f] = change
		}
	}
}

// settleChanges drops the fields that end as they began, and the rows left
// with none.
func settleChanges(e *model.AutomationEvent) {
	for id, fields := range e.Changes {
		for f, change := range fields {
			if sameValue(change.Old, change.New) {
				delete(fields, f)
			}
		}

		if len(fields) == 0 {
			delete(e.Changes, id)
		}
	}

	e.RowIDs = slices.DeleteFunc(e.RowIDs, func(id string) bool { return e.Changes[id] == nil })
}

// Requeue gives back the events and runs a stopped server left claimed or
// running since before, and lets the events of a batch that was never
// released go, unmerged.
func (r *automationRepository) Requeue(ctx context.Context, before int64) error {
	_, err := r.Db.ExecContext(ctx, `UPDATE workspace_automation_events SET status = ?, claimed_by = '', claimed_at = 0
		WHERE status = ? AND claimed_at < ?`, model.AutomationEventPending, model.AutomationEventClaimed, before)
	if err != nil {
		return err
	}

	_, err = r.Db.ExecContext(ctx, `UPDATE workspace_automation_events SET status = ? WHERE status = ? AND created_at < ?`,
		model.AutomationEventPending, model.AutomationEventHeld, before)
	if err != nil {
		return err
	}

	_, err = r.Db.ExecContext(ctx, `UPDATE workspace_automation_runs SET status = ? WHERE status = ? AND started_at < ?`,
		model.AutomationRunQueued, model.AutomationRunRunning, before)

	return err
}

// Cleanup deletes done events after a day, runs after keep days, also those
// still queued, and failed runs after keepFailed days, and of each
// automation's done and skipped runs keeps only the newest
// model.AutomationKeepRuns.
func (r *automationRepository) Cleanup(ctx context.Context, now int64, keep, keepFailed int) error {
	if err := r.capRuns(ctx); err != nil {
		return err
	}

	day := int64(24 * 60 * 60)
	_, err := r.Db.ExecContext(ctx, `DELETE FROM workspace_automation_events WHERE status = ? AND created_at < ?`,
		model.AutomationEventDone, now-day)
	if err != nil {
		return err
	}

	_, err = r.Db.ExecContext(ctx, `DELETE FROM workspace_automation_runs WHERE status NOT IN (?, ?) AND created_at < ?`,
		model.AutomationRunFailed, model.AutomationRunRunning, now-int64(keep)*day)
	if err != nil {
		return err
	}

	_, err = r.Db.ExecContext(ctx, `DELETE FROM workspace_automation_runs WHERE status = ? AND created_at < ?`,
		model.AutomationRunFailed, now-int64(keepFailed)*day)

	return err
}

func (r *automationRepository) capRuns(ctx context.Context) error {
	ids, err := queryIDsTx(ctx, r.Db, `SELECT automation_id FROM workspace_automation_runs WHERE status IN (?, ?)
		GROUP BY automation_id HAVING COUNT(*) > ?`, model.AutomationRunDone, model.AutomationRunSkipped, model.AutomationKeepRuns)
	if err != nil {
		return err
	}

	for _, id := range ids {
		var at int64
		var last string
		err := r.Db.QueryRowContext(ctx, `SELECT created_at, id FROM workspace_automation_runs
			WHERE automation_id = ? AND status IN (?, ?) ORDER BY created_at DESC, id DESC LIMIT 1 OFFSET ?`,
			id, model.AutomationRunDone, model.AutomationRunSkipped, model.AutomationKeepRuns-1).Scan(&at, &last)
		if err != nil {
			return err
		}

		_, err = r.Db.ExecContext(ctx, `DELETE FROM workspace_automation_runs WHERE automation_id = ? AND status IN (?, ?)
			AND (created_at < ? OR created_at = ? AND id < ?)`,
			id, model.AutomationRunDone, model.AutomationRunSkipped, at, at, last)
		if err != nil {
			return err
		}
	}

	return nil
}
