// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/twigex/twigex/model"
)

// A table's totals are kept in workspace_table_totals as a base built from
// its rows, plus the deltas each write adds in workspace_table_total_deltas,
// until they are folded into the base. workspace_table_stats holds the
// epoch the base was built at: a write tags its delta with the epoch it reads
// under a shared lock, so a build that bumps the epoch under an exclusive one
// knows which writes its snapshot holds.
const (
	totalsNone     = "none"
	totalsBuilding = "building"
	totalsReady    = "ready"

	// staleField is the field of a delta that tells of a write no delta
	// follows, such as one statement over many rows: the totals hold again
	// only once a build has read the rows after it.
	staleField = "*"
	// trackedStatus is the status of the base row that says a field is
	// totalled at all, so a field with no numbers is told from one not kept.
	trackedStatus = "*"
	// rowsField is the field whose numbers count a status's rows.
	rowsField = ""

	// totalsBusyTries is how often a build or a count tries to lock a
	// table's stats row while writes hold it, a few ms apart, before it
	// leaves the table for the next round.
	totalsBusyTries = 20
	// foldBatch is the most deltas one fold moves into the base.
	foldBatch = 5000
)

var plainTotalNumber = regexp.MustCompile(model.PlainNumberPattern)

type totalsKey struct{ field, status string }

type totalsPart struct {
	total           big.Int
	numbers, others int64
}

// totalsChange is what a write adds to a table's totals, by field and status.
type totalsChange map[totalsKey]*totalsPart

func (c totalsChange) part(field, status string) *totalsPart {
	k := totalsKey{field, status}
	if c[k] == nil {
		c[k] = &totalsPart{}
	}

	return c[k]
}

// totalsRow is a live row as its totals read it.
type totalsRow struct {
	status string
	values map[string]*string
}

// add adds what a row gives the totals, or takes it away with sign -1.
func (c totalsChange) add(row totalsRow, sign int64) {
	c.part(rowsField, row.status).numbers += sign
	for field, v := range row.values {
		if v == nil {
			continue
		}

		if cents, ok := plainCents(*v); ok {
			p := c.part(field, row.status)
			p.total.Add(&p.total, new(big.Int).Mul(cents, big.NewInt(sign)))
			p.numbers += sign

			continue
		}

		if *v != "" {
			c.part(field, row.status).others += sign
		}
	}
}

// plainCents reads a plain number, model.PlainNumberPattern, in cents.
func plainCents(text string) (*big.Int, bool) {
	if !plainTotalNumber.MatchString(text) {
		return nil, false
	}

	whole, fraction, _ := strings.Cut(text, ".")
	fraction = (fraction + "00")[:2]

	return new(big.Int).SetString(whole+fraction, 10)
}

// centsText writes cents as the decimal a DECIMAL(30,2) column takes.
func centsText(cents *big.Int) string {
	text := new(big.Int).Abs(cents).String()
	if len(text) < 3 {
		text = strings.Repeat("0", 3-len(text)) + text
	}

	sign := ""
	if cents.Sign() < 0 {
		sign = "-"
	}

	return sign + text[:len(text)-2] + "." + text[len(text)-2:]
}

type totalsDB interface {
	querier
	execer
}

// totalsTableID is the id of the task table named tableName, "" for a table
// that keeps no totals, such as one of a field's options.
func (w *workspaceRepository) totalsTableID(ctx context.Context, db querier, tableName string) (string, error) {
	if kept, ok := w.totalsTables.Load(tableName); ok {
		return kept.(string), nil
	}

	var id string
	err := db.QueryRowContext(ctx, `SELECT id FROM workspace_tables WHERE name = ? AND linked = 0 AND single_select = 0`, tableName).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	w.totalsTables.Store(tableName, id)

	return id, nil
}

// keptEpochTx reads, under a shared lock held to the end of the
// transaction, the epoch a write to the table tags its delta with; kept is
// false when the table keeps no totals.
func keptEpochTx(ctx context.Context, tx querier, tableID string) (epoch int64, kept bool, err error) {
	var state string
	err = tx.QueryRowContext(ctx, `SELECT epoch, totals_state FROM workspace_table_stats WHERE table_id = ? LOCK IN SHARE MODE`, tableID).Scan(&epoch, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}

	return epoch, err == nil && state != totalsNone, err
}

// totalledFields are the fields of a table its totals add up: those with a
// plain number column.
func (w *workspaceRepository) totalledFields(ctx context.Context, db querier, tableName string) ([]string, error) {
	typed, err := w.typedColumnsOf(ctx, db, tableName)
	if err != nil {
		return nil, err
	}

	return slices.Sorted(maps.Keys(typed.plain)), nil
}

// totalsAroundTx runs write, a statement of tx that changes the rows ids of
// the table, and keeps the table's totals in step: what the rows gave them
// before is taken away and what they give after is added, as one delta of
// tx. written names the columns write sets, nil for rows added or deleted.
func (w *workspaceRepository) totalsAroundTx(ctx context.Context, tx *sql.Tx, tableName string, ids, written []string, write func() error) error {
	if len(ids) == 0 {
		return write()
	}

	fields, err := w.totalledFields(ctx, tx, tableName)
	if err != nil {
		return err
	}

	if written != nil && !slices.ContainsFunc(written, func(c string) bool {
		return c == "status" || c == "deleted_at" || slices.Contains(fields, c)
	}) {
		return write()
	}

	tableID, err := w.totalsTableID(ctx, tx, tableName)
	if err != nil || tableID == "" {
		if err != nil {
			return err
		}

		return write()
	}

	epoch, kept, err := keptEpochTx(ctx, tx, tableID)
	if err != nil {
		return err
	}

	if !kept {
		return write()
	}

	before, err := totalsRowsTx(ctx, tx, tableName, fields, ids, true)
	if err != nil {
		return err
	}

	if err := write(); err != nil {
		return err
	}

	after, err := totalsRowsTx(ctx, tx, tableName, fields, ids, false)
	if err != nil {
		return err
	}

	change := totalsChange{}
	for _, row := range before {
		change.add(row, -1)
	}

	for _, row := range after {
		change.add(row, 1)
	}

	return insertDeltasTx(ctx, tx, tableID, epoch, change)
}

// totalsRowsTx reads the live rows among ids as their totals read them.
func totalsRowsTx(ctx context.Context, tx *sql.Tx, tableName string, fields, ids []string, lock bool) ([]totalsRow, error) {
	if err := checkIdents(append([]string{tableName}, fields...)...); err != nil {
		return nil, err
	}

	columns := ""
	for _, f := range fields {
		columns += ", `" + f + "`"
	}

	query := "SELECT COALESCE(status, '')" + columns + " FROM `" + tableName + "` WHERE id IN (" + sqlPlaceholders(len(ids)) + ") AND (deleted_at IS NULL OR deleted_at = 0)"
	if lock {
		query += " FOR UPDATE"
	}

	rows, err := tx.QueryContext(ctx, query, toInterfaceSlice(ids)...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var read []totalsRow
	for rows.Next() {
		row := totalsRow{values: make(map[string]*string, len(fields))}
		values := make([]sql.NullString, len(fields))
		dest := []any{&row.status}
		for i := range values {
			dest = append(dest, &values[i])
		}

		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}

		for i, f := range fields {
			if values[i].Valid {
				row.values[f] = &values[i].String
			}
		}

		read = append(read, row)
	}

	return read, rows.Err()
}

func insertDeltasTx(ctx context.Context, tx execer, tableID string, epoch int64, change totalsChange) error {
	var values []string
	var args []any
	for _, k := range slices.SortedFunc(maps.Keys(change), func(a, b totalsKey) int {
		return strings.Compare(a.field+"\x00"+a.status, b.field+"\x00"+b.status)
	}) {
		p := change[k]
		if p.total.Sign() == 0 && p.numbers == 0 && p.others == 0 {
			continue
		}

		values = append(values, "(?, ?, ?, ?, ?, ?, ?)")
		args = append(args, tableID, epoch, k.field, k.status, centsText(&p.total), p.numbers, p.others)
	}

	if len(values) == 0 {
		return nil
	}

	_, err := tx.ExecContext(ctx, `INSERT INTO workspace_table_total_deltas (table_id, epoch, field, status, total, numbers, others) VALUES `+strings.Join(values, ", "), args...)

	return err
}

// staleTotalsTx tells, in the transaction of a write that changes the
// table's rows without a delta, that its totals do not hold until a build
// reads its rows again.
func (w *workspaceRepository) staleTotalsTx(ctx context.Context, db totalsDB, tableName string) error {
	tableID, err := w.totalsTableID(ctx, db, tableName)
	if err != nil || tableID == "" {
		return err
	}

	if _, kept, err := keptEpochTx(ctx, db, tableID); err != nil || !kept {
		return err
	}

	_, err = db.ExecContext(ctx, `INSERT INTO workspace_table_total_deltas (table_id, epoch, field) VALUES (?, 0, ?)`, tableID, staleField)

	return err
}

// MarkEveryTableTotalsStale has every kept table's totals built again: a
// server of an older version may have written rows without their deltas.
func (w *workspaceRepository) MarkEveryTableTotalsStale(ctx context.Context) error {
	ids, err := queryIDsTx(ctx, w.Db, `SELECT table_id FROM workspace_table_stats WHERE totals_state <> ?`, totalsNone)
	if err != nil {
		return err
	}

	for _, id := range ids {
		if _, err := w.Db.ExecContext(ctx, `INSERT INTO workspace_table_total_deltas (table_id, epoch, field) VALUES (?, 0, ?)`, id, staleField); err != nil {
			return err
		}
	}

	return nil
}

// tableBusy is whether a lock taken without waiting found the row held.
func tableBusy(err error) bool {
	var my *mysql.MySQLError

	return errors.As(err, &my) && (my.Number == 3572 || my.Number == 1205 || my.Number == 1213)
}

// lockStatsTx locks a table's stats row without waiting, so that a job never
// queues behind the writes that hold it shared and the writes behind it never
// wait for the job. It tries a few times before it gives up with busy.
func lockStatsTx(ctx context.Context, db *sql.DB, tableID string, locked func(tx *sql.Tx, epoch int64, state string) error) (busy bool, err error) {
	for try := 0; try < totalsBusyTries; try++ {
		if try > 0 {
			time.Sleep(time.Duration(5+try*5) * time.Millisecond)
		}

		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return false, err
		}

		var epoch int64
		var state string
		err = tx.QueryRowContext(ctx, `SELECT epoch, totals_state FROM workspace_table_stats WHERE table_id = ? FOR UPDATE NOWAIT`, tableID).Scan(&epoch, &state)
		if tableBusy(err) {
			tx.Rollback()
			continue
		}

		if err == nil {
			err = locked(tx, epoch, state)
		}

		if err == nil {
			err = tx.Commit()
		}

		if err != nil {
			tx.Rollback()
			return false, err
		}

		return false, nil
	}

	return true, nil
}

func (w *workspaceRepository) ensureStatsRow(ctx context.Context, tableID string) error {
	_, err := w.Db.ExecContext(ctx, `INSERT IGNORE INTO workspace_table_stats (table_id) VALUES (?)`, tableID)

	return err
}

// BuildTableTotals works a table's totals out from its rows, without
// stopping its writes: the rows are read in a snapshot taken while the epoch
// is bumped, and the writes after it keep their deltas. built is false when
// the table's writes kept it busy; a later round tries again.
func (w *workspaceRepository) BuildTableTotals(ctx context.Context, tableID string) (built bool, err error) {
	var tableName string
	err = w.Db.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ? AND linked = 0 AND single_select = 0 AND (deleted_at IS NULL OR deleted_at = 0)`, tableID).Scan(&tableName)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	fields, err := w.totalledFields(ctx, w.Db, tableName)
	if err != nil {
		return false, err
	}

	if err := w.ensureStatsRow(ctx, tableID); err != nil {
		return false, err
	}

	snapshot, err := w.Db.Conn(ctx)
	if err != nil {
		return false, err
	}

	defer snapshot.Close()

	var read *sql.Tx
	var epoch int64
	busy, err := lockStatsTx(ctx, w.Db, tableID, func(tx *sql.Tx, current int64, _ string) error {
		var begun error
		if read, begun = snapshot.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}); begun != nil {
			return begun
		}

		var one int
		if err := read.QueryRowContext(ctx, `SELECT 1 FROM workspace_table_stats WHERE table_id = ?`, tableID).Scan(&one); err != nil {
			return err
		}

		epoch = current + 1
		_, err := tx.ExecContext(ctx, `UPDATE workspace_table_stats SET epoch = ?, totals_state = ? WHERE table_id = ?`, epoch, totalsBuilding, tableID)

		return err
	})
	if read != nil {
		defer read.Rollback()
	}

	if busy || err != nil {
		return false, err
	}

	base, rows, err := scanTotalsTx(ctx, read, tableName, fields)
	if err != nil {
		return false, err
	}

	stale, err := queryIDsTx(ctx, read, `SELECT id FROM workspace_table_total_deltas WHERE table_id = ? AND epoch = 0 AND field = ?`, tableID, staleField)
	if err != nil {
		return false, err
	}

	read.Rollback()

	done := false
	busy, err = lockStatsTx(ctx, w.Db, tableID, func(tx *sql.Tx, current int64, _ string) error {
		if current != epoch {
			return nil
		}

		if err := replaceBaseTx(ctx, tx, tableID, epoch, base); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM workspace_table_total_deltas WHERE table_id = ? AND epoch > 0 AND epoch < ?`, tableID, epoch); err != nil {
			return err
		}

		for chunk := range slices.Chunk(stale, 500) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM workspace_table_total_deltas WHERE id IN (`+sqlPlaceholders(len(chunk))+`)`, toInterfaceSlice(chunk)...); err != nil {
				return err
			}
		}

		done = true
		_, err := tx.ExecContext(ctx, `UPDATE workspace_table_stats SET totals_state = ?, totals_built_at = ?, row_count = ? WHERE table_id = ?`,
			totalsReady, time.Now().Unix(), rows, tableID)

		return err
	})

	return done && !busy && err == nil, err
}

// scanTotalsTx totals a table's live rows by status, as a build's base.
func scanTotalsTx(ctx context.Context, tx *sql.Tx, tableName string, fields []string) (totalsChange, int64, error) {
	if err := checkIdents(append([]string{tableName}, fields...)...); err != nil {
		return nil, 0, err
	}

	list := "COALESCE(main.status, ''), COUNT(*)"
	for _, f := range fields {
		col, plain := "main.`"+f+"`", "main.`"+model.PlainColumn(f)+"`"
		list += ", COALESCE(CAST(SUM(" + plain + ") AS CHAR), '0'), COUNT(" + plain + "), COUNT(CASE WHEN CHAR_LENGTH(" + col + ") > 0 AND " + plain + " IS NULL THEN 1 END)"
	}

	rows, err := tx.QueryContext(ctx, "SELECT "+list+" FROM `"+tableName+"` AS main WHERE "+taskSourceWhere+" GROUP BY COALESCE(main.status, '')")
	if err != nil {
		return nil, 0, err
	}

	defer rows.Close()

	base := totalsChange{}
	for _, f := range fields {
		base.part(f, trackedStatus)
	}

	var count int64
	for rows.Next() {
		var status string
		var n int64
		sums := make([]string, len(fields))
		numbers := make([]int64, len(fields))
		others := make([]int64, len(fields))
		dest := []any{&status, &n}
		for i := range fields {
			dest = append(dest, &sums[i], &numbers[i], &others[i])
		}

		if err := rows.Scan(dest...); err != nil {
			return nil, 0, err
		}

		count += n
		base.part(rowsField, status).numbers += n
		for i, f := range fields {
			cents, ok := decimalCents(sums[i])
			if !ok {
				return nil, 0, fmt.Errorf("total of %s reads %q", f, sums[i])
			}

			p := base.part(f, status)
			p.total.Add(&p.total, cents)
			p.numbers += numbers[i]
			p.others += others[i]
		}
	}

	return base, count, rows.Err()
}

// decimalCents reads a DECIMAL the database gives back, in cents.
func decimalCents(text string) (*big.Int, bool) {
	whole, fraction, _ := strings.Cut(text, ".")
	if strings.TrimRight(fraction[min(2, len(fraction)):], "0") != "" {
		return nil, false
	}

	fraction = (fraction + "00")[:2]

	return new(big.Int).SetString(whole+fraction, 10)
}

func replaceBaseTx(ctx context.Context, tx *sql.Tx, tableID string, epoch int64, base totalsChange) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM workspace_table_totals WHERE table_id = ?`, tableID); err != nil {
		return err
	}

	keys := slices.SortedFunc(maps.Keys(base), func(a, b totalsKey) int {
		return strings.Compare(a.field+"\x00"+a.status, b.field+"\x00"+b.status)
	})

	for chunk := range slices.Chunk(keys, 500) {
		values := make([]string, len(chunk))
		args := make([]any, 0, 7*len(chunk))
		for i, k := range chunk {
			p := base[k]
			values[i] = "(?, ?, ?, ?, ?, ?, ?)"
			args = append(args, tableID, k.field, k.status, epoch, centsText(&p.total), p.numbers, p.others)
		}

		if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_table_totals (table_id, field, status, epoch, total, numbers, others) VALUES `+strings.Join(values, ", "), args...); err != nil {
			return err
		}
	}

	return nil
}

// FoldTableTotals moves the deltas of a built table into its base, so that
// reading its totals reads few rows.
func (w *workspaceRepository) FoldTableTotals(ctx context.Context, tableID string) error {
	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}

	defer tx.Rollback()

	epoch, kept, err := keptEpochTx(ctx, tx, tableID)
	if err != nil || !kept {
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT id, field, status, CAST(total AS CHAR), numbers, others FROM workspace_table_total_deltas
		WHERE table_id = ? AND epoch = ? ORDER BY id LIMIT `+fmt.Sprint(foldBatch)+` FOR UPDATE`, tableID, epoch)
	if err != nil {
		return err
	}

	change := totalsChange{}
	var ids []string
	for rows.Next() {
		var id, field, status, total string
		var numbers, others int64
		if err := rows.Scan(&id, &field, &status, &total, &numbers, &others); err != nil {
			rows.Close()
			return err
		}

		cents, ok := decimalCents(total)
		if !ok {
			rows.Close()
			return fmt.Errorf("delta %s reads %q", id, total)
		}

		ids = append(ids, id)
		p := change.part(field, status)
		p.total.Add(&p.total, cents)
		p.numbers += numbers
		p.others += others
	}

	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return err
	}

	for _, k := range slices.SortedFunc(maps.Keys(change), func(a, b totalsKey) int {
		return strings.Compare(a.field+"\x00"+a.status, b.field+"\x00"+b.status)
	}) {
		p := change[k]
		_, err := tx.ExecContext(ctx, `INSERT INTO workspace_table_totals (table_id, field, status, epoch, total, numbers, others) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE total = total + VALUES(total), numbers = numbers + VALUES(numbers), others = others + VALUES(others)`,
			tableID, k.field, k.status, epoch, centsText(&p.total), p.numbers, p.others)
		if err != nil {
			return err
		}
	}

	for chunk := range slices.Chunk(ids, 500) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM workspace_table_total_deltas WHERE id IN (`+sqlPlaceholders(len(chunk))+`)`, toInterfaceSlice(chunk)...); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// TotalsWork lists the tables whose totals are to be built, because they
// are large and have none, are stale, or were built over a day ago, and
// those that have deltas to fold.
func (w *workspaceRepository) TotalsWork(ctx context.Context, minRows int64, builtBefore int64) (build, fold []string, err error) {
	rows, err := w.Db.QueryContext(ctx, `SELECT s.table_id, s.totals_state, s.row_count, s.totals_built_at,
			EXISTS (SELECT 1 FROM workspace_table_total_deltas d WHERE d.table_id = s.table_id AND d.epoch = 0 AND d.field = ?),
			EXISTS (SELECT 1 FROM workspace_table_total_deltas d WHERE d.table_id = s.table_id AND d.epoch = s.epoch)
		FROM workspace_table_stats s
		JOIN workspace_tables t ON t.id = s.table_id AND (t.deleted_at IS NULL OR t.deleted_at = 0)
		ORDER BY s.table_id`, staleField)
	if err != nil {
		return nil, nil, err
	}

	defer rows.Close()

	for rows.Next() {
		var id, state string
		var count, builtAt int64
		var stale, pending bool
		if err := rows.Scan(&id, &state, &count, &builtAt, &stale, &pending); err != nil {
			return nil, nil, err
		}

		switch {
		case state == totalsNone && count >= minRows,
			state == totalsBuilding,
			state == totalsReady && (stale || builtAt < builtBefore):
			build = append(build, id)
		case state == totalsReady && pending:
			fold = append(fold, id)
		}
	}

	return build, fold, rows.Err()
}

// CountTableRows counts the live rows of every task table into its stats,
// and gives the counts by table id. A table whose writes keep its stats row
// busy keeps its last count.
func (w *workspaceRepository) CountTableRows(ctx context.Context) (map[string]int64, error) {
	rows, err := w.Db.QueryContext(ctx, `SELECT id, name FROM workspace_tables WHERE linked = 0 AND single_select = 0 AND (deleted_at IS NULL OR deleted_at = 0) ORDER BY id`)
	if err != nil {
		return nil, err
	}

	tables := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}

		tables[id] = name
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	counts := map[string]int64{}
	for _, id := range slices.Sorted(maps.Keys(tables)) {
		if checkIdents(tables[id]) != nil {
			continue
		}

		var n int64
		err := w.Db.QueryRowContext(ctx, "SELECT COUNT(*) FROM `"+tables[id]+"` AS main WHERE "+taskSourceWhere).Scan(&n)
		var my *mysql.MySQLError
		if errors.As(err, &my) && (my.Number == 1146 || my.Number == 1054) {
			continue
		}

		if err != nil {
			return nil, err
		}

		counts[id] = n
		if err := w.ensureStatsRow(ctx, id); err != nil {
			return nil, err
		}

		if _, err := lockStatsTx(ctx, w.Db, id, func(tx *sql.Tx, _ int64, _ string) error {
			_, err := tx.ExecContext(ctx, `UPDATE workspace_table_stats SET row_count = ? WHERE table_id = ?`, n, id)
			return err
		}); err != nil {
			return nil, err
		}
	}

	return counts, nil
}

// KeptColumnTotals gives the totals of columns over a table's live rows
// whose status statuses picks, all rows for nil, from its kept totals, with
// the least and greatest number of the columns extremes marks. ok is false
// when they cannot be read so: the table keeps none or they are not current,
// it has subtasks, or a column holds a value that is neither blank nor a
// plain number, which only the rows tell.
func (w *workspaceRepository) KeptColumnTotals(ctx context.Context, tableName string, statuses *model.StatusFilter, columns []string, extremes []bool) (totals []model.ColumnTotals, ok bool, err error) {
	if err := checkIdents(append([]string{tableName}, columns...)...); err != nil {
		return nil, false, err
	}

	tableID, err := w.totalsTableID(ctx, w.Db, tableName)
	if err != nil || tableID == "" {
		return nil, false, err
	}

	rows, err := w.Db.QueryContext(ctx, `SELECT 'b', field, status, 0, CAST(total AS CHAR), numbers, others FROM workspace_table_totals WHERE table_id = ?
		UNION ALL SELECT 'd', field, status, epoch, CAST(total AS CHAR), numbers, others FROM workspace_table_total_deltas WHERE table_id = ?
		UNION ALL SELECT 's', totals_state, '', epoch, '0', 0, 0 FROM workspace_table_stats WHERE table_id = ?`, tableID, tableID, tableID)
	if err != nil {
		return nil, false, err
	}

	type part struct {
		kind, field, status string
		epoch               int64
		total               string
		numbers, others     int64
	}

	var parts []part
	var state string
	var epoch int64
	for rows.Next() {
		var p part
		if err := rows.Scan(&p.kind, &p.field, &p.status, &p.epoch, &p.total, &p.numbers, &p.others); err != nil {
			rows.Close()
			return nil, false, err
		}

		if p.kind == "s" {
			state, epoch = p.field, p.epoch
		}

		parts = append(parts, p)
	}

	rows.Close()
	if err := rows.Err(); err != nil || state != totalsReady {
		return nil, false, err
	}

	picked := func(status string) bool {
		if statuses == nil {
			return true
		}

		return slices.Contains(statuses.Values, status) != statuses.Not
	}

	sums := make(map[string]*totalsPart, len(columns))
	for _, c := range columns {
		sums[c] = nil
	}

	for _, p := range parts {
		switch {
		case p.kind == "d" && p.epoch == 0 && p.field == staleField:
			return nil, false, nil
		case p.kind == "b" && p.status == trackedStatus:
			if _, wanted := sums[p.field]; wanted {
				sums[p.field] = &totalsPart{}
			}
		}
	}

	for _, p := range parts {
		sum := sums[p.field]
		if sum == nil || p.kind == "s" || p.status == trackedStatus || p.kind == "d" && p.epoch != epoch || !picked(p.status) {
			continue
		}

		cents, valid := decimalCents(p.total)
		if !valid {
			return nil, false, fmt.Errorf("kept total of %s reads %q", p.field, p.total)
		}

		sum.total.Add(&sum.total, cents)
		sum.numbers += p.numbers
		sum.others += p.others
	}

	for _, c := range columns {
		if sums[c] == nil || sums[c].others != 0 {
			return nil, false, nil
		}
	}

	table := "`" + tableName + "`"
	if has, err := w.hasSubtasks(ctx, table); err != nil || has {
		return nil, false, err
	}

	totals = make([]model.ColumnTotals, len(columns))
	for i, c := range columns {
		s := sums[c]
		totals[i].Count = int(s.numbers)
		if s.numbers == 0 {
			continue
		}

		totals[i].Sum = centsText(&s.total)
		if i < len(extremes) && extremes[i] {
			if totals[i].Min, totals[i].Max, err = w.typedExtremes(ctx, table, c, statuses); err != nil {
				return nil, false, err
			}
		}
	}

	return totals, true, nil
}

// typedExtremes reads the least and the greatest number of a column from its
// typed column's index.
func (w *workspaceRepository) typedExtremes(ctx context.Context, table, field string, statuses *model.StatusFilter) (low, high string, err error) {
	typed := "main.`" + model.TypedColumn(field) + "`"
	where := taskSourceWhere + " AND " + typed + " IS NOT NULL"
	var args []any
	if statuses != nil {
		in := "main.status IN (" + sqlPlaceholders(len(statuses.Values)) + ")"
		if statuses.Not {
			in = "(main.status NOT IN (" + sqlPlaceholders(len(statuses.Values)) + ") OR main.status IS NULL)"
		}

		where += " AND " + in
		args = toInterfaceSlice(statuses.Values)
	}

	for _, end := range []struct {
		to    *string
		order string
	}{{&low, "ASC"}, {&high, "DESC"}} {
		query := "SELECT CAST(" + typed + " AS DECIMAL(65,20)) FROM " + table + " AS main WHERE " + where + " ORDER BY " + typed + " " + end.order + " LIMIT 1"
		var v sql.NullString
		if err := w.Db.QueryRowContext(ctx, query, args...).Scan(&v); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", "", err
		}

		*end.to = v.String
	}

	return low, high, nil
}

// TableClock gives how a table's calculations that read the clock are kept,
// model.ClockRead when none is set, and when they were last stored again.
func (w *workspaceRepository) TableClock(ctx context.Context, tableID string) (mode string, refreshedAt int64, err error) {
	err = w.Db.QueryRowContext(ctx, `SELECT clock_mode, clock_refreshed_at FROM workspace_table_stats WHERE table_id = ?`, tableID).Scan(&mode, &refreshedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ClockRead, 0, nil
	}

	return mode, refreshedAt, err
}

// SetTableClock keeps how a table's calculations that read the clock are
// kept and when they were last stored again. busy is true when the table's
// writes kept its stats row; nothing changed.
func (w *workspaceRepository) SetTableClock(ctx context.Context, tableID, mode string, refreshedAt int64) (busy bool, err error) {
	if err := w.ensureStatsRow(ctx, tableID); err != nil {
		return false, err
	}

	return lockStatsTx(ctx, w.Db, tableID, func(tx *sql.Tx, _ int64, _ string) error {
		_, err := tx.ExecContext(ctx, `UPDATE workspace_table_stats SET clock_mode = ?, clock_refreshed_at = ? WHERE table_id = ?`, mode, refreshedAt, tableID)
		return err
	})
}
