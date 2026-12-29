// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/twigex/twigex/model"
)

// SetDocumentRules gives the store the engine that works out a document's
// calculated fields and totals on every save.
func (w *workspaceRepository) SetDocumentRules(rules model.DocumentRules) {
	w.documentRules = rules
}

// SetAutomationsOn says whether saves record events for automations.
func (w *workspaceRepository) SetAutomationsOn(on bool) {
	w.automationsOff = !on
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type txKey struct{}

// withTx gives ctx the save's transaction for the document rules, so that
// what they read goes through it. Taking a second connection while the save
// holds one waits forever once saves hold every connection of the pool.
func withTx(ctx context.Context, q querier) context.Context {
	if tx, ok := q.(*sql.Tx); ok {
		return context.WithValue(ctx, txKey{}, tx)
	}

	return ctx
}

// reader is the transaction ctx carries, or the pool.
func (w *workspaceRepository) reader(ctx context.Context) querier {
	if tx, ok := ctx.Value(txKey{}).(*sql.Tx); ok {
		return tx
	}

	return w.Db
}

// docTable is a table that takes part in documents: it holds the lines of
// another table, or another table holds its lines, or it has rules. A table
// that does none of these but has row formulas is one too, whose saves only
// store them.
type docTable struct {
	id, name    string
	linesOf     string
	linkField   string
	rules       model.TableRules
	linesTables []string
	rowFormulas []string
}

func (t *docTable) isParent() bool {
	return len(t.linesTables) > 0
}

// kept answers whether the table's rules keep a field, so nobody types it.
func (t *docTable) kept(field string) bool {
	if n := t.rules.AutoNumber; n != nil && n.Field == field {
		return true
	}

	if slices.ContainsFunc(t.rules.SetFields, func(r model.TableSetField) bool { return r.Field == field }) {
		return true
	}

	return slices.ContainsFunc(t.rules.Totals, func(r model.TableTotalRule) bool {
		return r.TargetField == field && slices.Contains(t.linesTables, r.LinesTableID)
	})
}

// isDocument answers whether the table holds lines or is lines, rather than
// only having rules.
func (t *docTable) isDocument() bool {
	return t.linesOf != "" || t.isParent()
}

// hasRules answers whether the table has a rule that works without lines.
func (t *docTable) hasRules() bool {
	r := t.rules
	return r.AutoNumber != nil || r.NameFrom != nil || len(r.FetchFrom) > 0 || len(r.SetFields) > 0
}

// onlyStores answers whether the table takes part only for its row formulas.
// Its rows keep no history of their saves, as a table without rules never
// has.
func (t *docTable) onlyStores() bool {
	return len(t.rowFormulas) > 0
}

type rowRef struct {
	tableID string
	ids     []string
}

// docSave is one save of documents, the parent rows with their lines. The
// parents are locked before anything of them is written, and once it is,
// their fetched values, numbers, calculations and totals are worked out in
// the same transaction. Tables that take no part in a document cost one
// lookup each and nothing else.
type docSave struct {
	w      *workspaceRepository
	tables map[string]*docTable
	// rows are the rows written, by table, with the fields written.
	rows map[string]map[string]map[string]bool
	// added are the rows the save adds, which take a number.
	added map[string]bool
	// fetch fills fetched values from a link the save changed. A form or
	// an app sends them as their page showed them, maybe changed by hand.
	fetch bool
	// deleting lets a cancelled document be deleted itself.
	deleting bool
	// skipClosed has lockTx note the rows of closed documents in closed
	// instead of refusing the save.
	skipClosed bool
	closed     map[string]bool
	// by is the user saving; the save is kept in each changed row's history
	// only when it is set.
	by string
	// before holds rows as they were before the caller wrote them.
	before map[string]map[string]any
	// placed and gone are the lines the save put under a parent or deleted.
	placed  map[string]bool
	gone    map[string]bool
	names   map[string]string
	history map[rowKey]*model.RowChanges
	// readers are the rows, by table, whose lookups or rollups read a value
	// or link the save wrote; their row formulas are stored again before it
	// ends. holders are the lookups and rollups that read each table.
	readers map[string]map[string]bool
	holders map[string][]rollupHolder
	// depth is how many stores of readers led to this save. Lookups that
	// read each other through stored calculations may never settle, so the
	// chain stops at model.MaxDocumentDepth.
	depth int
	// auto collects what the save gives the workspace's automations.
	auto *autoCapture
}

type rowKey struct{ tableID, id string }

func (w *workspaceRepository) newDocSave() *docSave {
	return &docSave{
		w:       w,
		tables:  map[string]*docTable{},
		rows:    map[string]map[string]map[string]bool{},
		added:   map[string]bool{},
		before:  map[string]map[string]any{},
		placed:  map[string]bool{},
		gone:    map[string]bool{},
		names:   map[string]string{},
		history: map[rowKey]*model.RowChanges{},
		readers: map[string]map[string]bool{},
		holders: map[string][]rollupHolder{},
		auto:    newAutoCapture(w.automationsOff),
	}
}

// table reads what a table's rules say of documents; nil for a table that
// takes no part in one.
func (d *docSave) table(ctx context.Context, q querier, tableID string) (*docTable, error) {
	if t, seen := d.tables[tableID]; seen {
		return t, nil
	}

	rows, err := q.QueryContext(ctx, `SELECT table_id, lines_of_table_id, lines_link_field, COALESCE(rules, '{}')
		FROM workspace_table_rules WHERE table_id = ? OR lines_of_table_id = ?`, tableID, tableID)
	if err != nil {
		return nil, err
	}

	t := &docTable{id: tableID}
	for rows.Next() {
		var id, linesOf, field, raw string
		if err := rows.Scan(&id, &linesOf, &field, &raw); err != nil {
			rows.Close()
			return nil, err
		}

		if id != tableID {
			t.linesTables = append(t.linesTables, id)
			continue
		}

		t.linesOf, t.linkField = linesOf, field
		if err := json.Unmarshal([]byte(raw), &t.rules); err != nil {
			rows.Close()
			return nil, err
		}
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if !t.isDocument() && !t.hasRules() {
		if d.w.documentRules != nil {
			t.rowFormulas = d.w.documentRules.RowFormulas(withTx(ctx, q), tableID)
		}

		if !t.onlyStores() {
			d.tables[tableID] = nil
			return nil, nil
		}
	}

	slices.Sort(t.linesTables)
	if err := q.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&t.name); err != nil {
		return nil, err
	}

	if err := checkIdents(t.name); err != nil {
		return nil, err
	}

	d.tables[tableID] = t
	return t, nil
}

// keptField answers whether the rules of a document table keep the field,
// or copy it from the record a link picks.
func (d *docSave) keptField(ctx context.Context, q querier, tableID, field string) (bool, error) {
	t, err := d.table(ctx, q, tableID)
	if err != nil || t == nil {
		return false, err
	}

	fetched := slices.ContainsFunc(t.rules.FetchFrom, func(r model.TableFetchRule) bool { return r.Field == field })

	return t.kept(field) || fetched, nil
}

// lockTx locks the documents the rows are or belong to, each once and all in
// one order, before any of the rows is written: a row that holds lines, and
// every parent up from a line. A submitted or cancelled document refuses
// the save, but for a cancelled one being deleted itself.
func (d *docSave) lockTx(ctx context.Context, tx *sql.Tx, refs ...rowRef) error {
	docs := map[string][]string{}
	owners := map[string][]string{}
	for _, ref := range refs {
		found, err := d.ownersTx(ctx, tx, ref.tableID, ref.ids, docs)
		if err != nil {
			return err
		}

		maps.Copy(owners, found)
	}

	var locked []string
	for _, tableID := range slices.Sorted(maps.Keys(docs)) {
		t := d.tables[tableID]
		ids := slices.Compact(slices.Sorted(slices.Values(docs[tableID])))
		for chunk := range slices.Chunk(ids, lineBatch) {
			rows, err := tx.QueryContext(ctx, "SELECT id FROM `"+t.name+"` WHERE id IN ("+sqlPlaceholders(len(chunk))+") ORDER BY id FOR UPDATE",
				toInterfaceSlice(chunk)...)
			if err != nil {
				return err
			}

			rows.Close()
		}

		locked = append(locked, ids...)
	}

	states, err := documentStatesTx(ctx, tx, locked)
	if err != nil {
		return err
	}

	d.closed = map[string]bool{}
	for row, docIDs := range owners {
		for _, id := range docIDs {
			state := states[id]
			if state == model.DocumentSubmitted || state == model.DocumentCancelled && (!d.deleting || id != row) {
				d.closed[row] = true
			}
		}
	}

	if len(d.closed) > 0 && !d.skipClosed {
		return model.ErrDocumentClosed
	}

	return d.auto.keepTx(ctx, tx, refs)
}

// ownersTx gives each row the documents it is or belongs to, from the row
// itself up through its parents, and adds them to docs by table.
func (d *docSave) ownersTx(ctx context.Context, tx querier, tableID string, ids []string, docs map[string][]string) (map[string][]string, error) {
	owners := map[string][]string{}
	from := map[string][]string{}
	for _, id := range ids {
		from[id] = []string{id}
	}

	for range model.MaxDocumentDepth {
		t, err := d.table(ctx, tx, tableID)
		if err != nil || t == nil || len(from) == 0 {
			return owners, err
		}

		if t.isParent() {
			for id, rows := range from {
				docs[t.id] = append(docs[t.id], id)
				for _, row := range rows {
					owners[row] = append(owners[row], id)
				}
			}
		}

		if t.linesOf == "" {
			return owners, nil
		}

		parents, err := lineParentsTx(ctx, tx, t.id, slices.Collect(maps.Keys(from)))
		if err != nil {
			return nil, err
		}

		up := map[string][]string{}
		for id, parent := range parents {
			up[parent] = append(up[parent], from[id]...)
		}

		tableID, from = t.linesOf, up
	}

	return nil, errors.New("documents nest too deep")
}

// documentStatesTx reads the state of each document that left the draft.
func documentStatesTx(ctx context.Context, q querier, ids []string) (map[string]string, error) {
	states := map[string]string{}
	for chunk := range slices.Chunk(ids, lineBatch) {
		rows, err := q.QueryContext(ctx, `SELECT row_id, state FROM workspace_document_states WHERE row_id IN (`+sqlPlaceholders(len(chunk))+`)`,
			toInterfaceSlice(chunk)...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var id, state string
			if err := rows.Scan(&id, &state); err != nil {
				rows.Close()
				return nil, err
			}

			states[id] = state
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return states, nil
}

// touch records that a row of the table was written, with the fields
// written; nothing for a table that takes no part in a document.
func (d *docSave) touch(ctx context.Context, q querier, tableID, rowID string, fields ...string) error {
	if err := d.noteReaders(ctx, q, tableID, rowID, fields, false); err != nil {
		return err
	}

	if err := d.auto.note(ctx, q, tableID, rowID, d.added[tableID+"/"+rowID], fields); err != nil {
		return err
	}

	t, err := d.table(ctx, q, tableID)
	if err != nil || t == nil {
		return err
	}

	if d.rows[tableID] == nil {
		d.rows[tableID] = map[string]map[string]bool{}
	}

	if d.rows[tableID][rowID] == nil {
		d.rows[tableID][rowID] = map[string]bool{}
	}

	for _, f := range fields {
		d.rows[tableID][rowID][f] = true
	}

	return nil
}

// noteReaders adds to readers the rows whose lookups read one of fields of a
// row, or whose rollups read one of them or link through it, or that read
// any of its fields with all, as the links stand now.
func (d *docSave) noteReaders(ctx context.Context, q querier, tableID, rowID string, fields []string, all bool) error {
	if len(fields) == 0 && !all {
		return nil
	}

	ctx = withTx(ctx, q)
	holders, seen := d.holders[tableID]
	if !seen {
		var err error
		if holders, err = d.w.rollupHolders(ctx, tableID); err != nil {
			return err
		}

		d.holders[tableID] = holders
	}

	for _, h := range holders {
		// A lookup's link is a field of the row that looks up, not of this one.
		reads := slices.Contains(fields, h.spec.SourceField) || (h.spec.Op != "LOOKUP" && slices.Contains(fields, h.spec.LinkField))
		if !all && !reads {
			continue
		}

		ids, err := d.w.holderRows(ctx, tableID, h, []string{rowID})
		if err != nil {
			return err
		}

		for _, id := range ids {
			if d.readers[h.tableID] == nil {
				d.readers[h.tableID] = map[string]bool{}
			}

			d.readers[h.tableID][id] = true
		}
	}

	return nil
}

// maxReadersInSave is how many rows a save stores again itself for their
// lookups and rollups; more, such as every invoice of a renamed customer,
// are stored by a job once the save is committed.
const maxReadersInSave = lineBatch

// storeReadersTx stores again the row formulas of the rows noteReaders
// found, which include their lookups. Rows of a submitted or cancelled
// document keep theirs.
func (d *docSave) storeReadersTx(ctx context.Context, tx *sql.Tx) error {
	readers := d.readers
	d.readers = map[string]map[string]bool{}
	if d.w.documentRules == nil || d.depth >= model.MaxDocumentDepth {
		return nil
	}

	count := 0
	for _, ids := range readers {
		count += len(ids)
	}

	if count > maxReadersInSave {
		return queueReadersTx(ctx, tx, readers, d.depth+1)
	}

	for _, tableID := range slices.Sorted(maps.Keys(readers)) {
		fields := d.w.documentRules.RowFormulas(withTx(ctx, tx), tableID)
		if len(fields) == 0 {
			continue
		}

		var name string
		if err := tx.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&name); err != nil {
			return err
		}

		if err := checkIdents(name); err != nil {
			return err
		}

		ids := slices.Sorted(maps.Keys(readers[tableID]))
		for chunk := range slices.Chunk(ids, lineBatch) {
			if err := d.w.storeAgainTx(ctx, tx, tableID, name, fields, chunk, d.depth+1); err != nil {
				return err
			}
		}
	}

	return nil
}

// queueReadersTx has a job store the readers again, in the save's
// transaction, so the job runs only if the save is committed and is still
// there to run after a restart.
func queueReadersTx(ctx context.Context, tx *sql.Tx, readers map[string]map[string]bool, depth int) error {
	payload := model.StoreReadersPayload{Readers: map[string][]string{}, Depth: depth}
	for tableID, ids := range readers {
		payload.Readers[tableID] = slices.Sorted(maps.Keys(ids))
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	now := time.Now().Unix()
	_, err = tx.ExecContext(ctx, "INSERT INTO jobs ("+jobColumns+") VALUES (?, ?, ?, NULL, ?, 0, NULL, ?, 0, 0, ?, NULL)",
		model.NewID(), model.JobTypeStoreReaders, model.JobStatusPending, data, now, now)

	return err
}

// RefreshReaders stores again the row formulas of a batch of a table's rows
// whose lookups or rollups read a row a save wrote; depth is how many such
// stores led to it.
func (w *workspaceRepository) RefreshReaders(ctx context.Context, tableID string, ids []string, depth int) error {
	if w.documentRules == nil || len(ids) == 0 {
		return nil
	}

	fields := w.documentRules.RowFormulas(ctx, tableID)
	if len(fields) == 0 {
		return nil
	}

	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}

	defer tx.Rollback()

	var name string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	}

	if err := checkIdents(name); err != nil {
		return err
	}

	if err := w.storeAgainTx(ctx, tx, tableID, name, fields, ids, depth); err != nil {
		return err
	}

	return tx.Commit()
}

// remember keeps a row as it is before the caller writes it, so its history
// shows the old values; nothing when no history is kept.
func (d *docSave) remember(ctx context.Context, tx *sql.Tx, tableID, rowID string) error {
	if err := d.auto.remember(ctx, tx, tableID, rowID); err != nil {
		return err
	}

	t, err := d.table(ctx, tx, tableID)
	if err != nil || t == nil || t.onlyStores() || d.by == "" {
		return err
	}

	row, err := d.w.SelectTaskByIDTx(tx, t.name, rowID)
	if err != nil || row == nil {
		return err
	}

	d.before[rowID] = *row
	return nil
}

// add records a row the save adds.
func (d *docSave) add(ctx context.Context, q querier, tableID, rowID string, fields ...string) error {
	d.added[tableID+"/"+rowID] = true
	return d.touch(ctx, q, tableID, rowID, fields...)
}

// finishTx works out every document the save touched: its rows' fetched
// values and calculations first, then each parent's totals over its lines,
// number and calculations. A parent waits until no table holding its lines
// has rows left to work out, so its totals read their final values.
func (d *docSave) finishTx(ctx context.Context, tx *sql.Tx) error {
	work := d.rows
	d.rows = map[string]map[string]map[string]bool{}

	for range model.MaxDocumentDepth {
		if len(work) == 0 {
			if err := d.storeReadersTx(ctx, tx); err != nil {
				return err
			}

			if err := d.auto.writeTx(ctx, tx); err != nil {
				return err
			}

			return d.writeHistoryTx(ctx, tx)
		}

		next := map[string]map[string]map[string]bool{}
		later := func(tableID, id string, fields map[string]bool) {
			if next[tableID] == nil {
				next[tableID] = map[string]map[string]bool{}
			}

			if next[tableID][id] == nil {
				next[tableID][id] = map[string]bool{}
			}

			maps.Copy(next[tableID][id], fields)
		}

		for _, tableID := range slices.Sorted(maps.Keys(work)) {
			t := d.tables[tableID]
			waits := slices.ContainsFunc(t.linesTables, func(lines string) bool { return work[lines] != nil })

			ids := slices.Sorted(maps.Keys(work[tableID]))
			if waits {
				for _, id := range ids {
					later(tableID, id, work[tableID][id])
				}

				continue
			}

			for _, id := range ids {
				if err := d.saveRowTx(ctx, tx, t, id, work[tableID][id]); err != nil {
					return err
				}
			}

			if t.linesOf == "" {
				continue
			}

			if _, err := d.table(ctx, tx, t.linesOf); err != nil {
				return err
			}

			parents, err := lineParentsTx(ctx, tx, t.id, ids)
			if err != nil {
				return err
			}

			for line, parent := range parents {
				later(t.linesOf, parent, nil)

				switch changes := d.changesOf(t.linesOf, parent); {
				case d.gone[line]:
					changes.LinesRemoved = append(changes.LinesRemoved, d.names[line])
				case d.placed[line]:
					changes.LinesAdded = append(changes.LinesAdded, d.names[line])
				}
			}
		}

		work = next
	}

	return errors.New("documents nest too deep")
}

// saveRowTx works out one row of a document and writes what changed. A
// deleted row is left as it is; its parent is still worked out.
func (d *docSave) saveRowTx(ctx context.Context, tx *sql.Tx, t *docTable, id string, fields map[string]bool) error {
	ctx = withTx(ctx, tx)
	row, err := d.w.SelectTaskByIDTx(tx, t.name, id)
	if err != nil || row == nil {
		return err
	}

	d.names[id] = fmt.Sprint(cmp.Or((*row)["name"], any("")))
	if deleted, _ := strconv.ParseInt(fmt.Sprint((*row)["deleted_at"]), 10, 64); deleted > 0 {
		d.gone[id] = true
		return nil
	}

	set := map[string]any{}
	for _, f := range t.rules.FetchFrom {
		if !d.fetch || !fields[f.LinkField] {
			continue
		}

		v, ok, err := fetchValueTx(ctx, tx, t.id, id, f)
		if err != nil {
			return err
		}

		if ok {
			set[f.Field] = v
		}
	}

	if rules := d.w.documentRules; rules != nil {
		for _, r := range t.rules.Totals {
			if !slices.Contains(t.linesTables, r.LinesTableID) {
				continue
			}

			values, err := d.lineValuesTx(ctx, tx, r.LinesTableID, id, r.SourceField)
			if err != nil {
				return err
			}

			// A blank total stays blank at 0 unless the row comes with its
			// lines, as an app submission's does.
			total := rules.Total(r.Op, values)
			if total == "0" && blank((*row)[r.TargetField]) && (!d.added[t.id+"/"+id] || len(values) == 0) {
				continue
			}

			set[r.TargetField] = total
		}
	}

	if n := t.rules.AutoNumber; n != nil && n.Field != "" && d.added[t.id+"/"+id] && blank((*row)[n.Field]) {
		v, err := takeNumberTx(ctx, tx, t, *n)
		if err != nil {
			return err
		}

		set[n.Field] = v
	}

	current := maps.Clone(*row)
	maps.Copy(current, set)
	rules := d.w.documentRules
	calculate := func() {
		if rules == nil {
			return
		}

		if calculated := rules.Calculate(ctx, t.id, []map[string]any{current}); len(calculated) == 1 {
			for field, v := range calculated[0] {
				if t.onlyStores() && !slices.Contains(t.rowFormulas, field) {
					continue
				}

				set[field] = v
				current[field] = v
			}
		}
	}

	calculate()

	var days map[string]any
	if rules != nil {
		days = setDays(ctx, rules, t, []map[string]any{current})[0]
	}

	for field, v := range days {
		if !sameDay((*row)[field], v) {
			set[field] = v
		}

		current[field] = v
	}

	name, err := d.nameTx(ctx, tx, t, id, current, fields, set)
	if err != nil {
		return err
	}

	if name != "" {
		set["name"] = name
		current["name"] = name
		d.names[id] = name
	}

	// Calculations may read the dates and the name worked out after them.
	if len(days) > 0 || name != "" {
		calculate()
	}

	changed := map[string]any{}
	for field, v := range set {
		if !sameValue((*row)[field], v) {
			changed[field] = v
		}
	}

	d.keepChanges(t.id, id, *row, fields, changed)
	if err := d.noteReaders(ctx, tx, t.id, id, slices.Collect(maps.Keys(changed)), false); err != nil {
		return err
	}

	return d.w.updateRowTx(ctx, tx, t.name, id, changed)
}

func (d *docSave) changesOf(tableID, id string) *model.RowChanges {
	key := rowKey{tableID, id}
	if d.history[key] == nil {
		d.history[key] = &model.RowChanges{}
	}

	return d.history[key]
}

// keepChanges notes, for the row's history, the fields the caller wrote
// with their values from before, and the fields the rules worked out.
func (d *docSave) keepChanges(tableID, id string, row map[string]any, written map[string]bool, worked map[string]any) {
	if d.by == "" || d.added[tableID+"/"+id] || d.tables[tableID].onlyStores() {
		return
	}

	before, remembered := d.before[id]
	if !remembered {
		before = row
	}

	now := maps.Clone(row)
	maps.Copy(now, worked)

	for _, field := range slices.Sorted(maps.Keys(now)) {
		_, isWorked := worked[field]
		if !isWorked && (!written[field] || !remembered) || sameValue(before[field], now[field]) {
			continue
		}

		changes := d.changesOf(tableID, id)
		changes.Fields = append(changes.Fields, model.FieldChange{Field: field, Old: before[field], New: now[field]})
	}
}

// writeHistoryTx adds the entries the rules give for the rows the save
// changed to their history, in one statement.
func (d *docSave) writeHistoryTx(ctx context.Context, tx *sql.Tx) error {
	if d.by == "" || len(d.history) == 0 || d.w.documentRules == nil {
		return nil
	}

	keys := slices.SortedFunc(maps.Keys(d.history), func(a, b rowKey) int {
		return cmp.Or(strings.Compare(a.tableID, b.tableID), strings.Compare(a.id, b.id))
	})

	rows := make([]model.SavedRow, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, model.SavedRow{TableID: key.tableID, ID: key.id, Added: d.added[key.tableID+"/"+key.id], Changes: *d.history[key]})
	}

	d.history = map[rowKey]*model.RowChanges{}

	entries, err := d.w.documentRules.SaveActivities(rows)
	if err != nil || len(entries) == 0 {
		return err
	}

	values := make([]string, 0, len(entries))
	args := make([]any, 0, 8*len(entries))
	for _, e := range entries {
		values = append(values, "(?, ?, ?, ?, ?, ?, ?, ?, UNIX_TIMESTAMP())")
		args = append(args, model.NewID(), model.AppProjects, e.Kind, d.by, d.by, e.ItemID, e.TableID, e.Parameters)
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO activity (id, app, type, user_id, affected_user, item_id, parent_id, parameters, created_at) VALUES `+
		strings.Join(values, ", "), args...)

	return err
}

func (w *workspaceRepository) updateRowTx(ctx context.Context, tx *sql.Tx, table, id string, values map[string]any) error {
	if len(values) == 0 {
		return nil
	}

	fields := slices.Sorted(maps.Keys(values))
	set := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields)+1)
	for _, f := range fields {
		column, err := quoteIdent(f)
		if err != nil {
			return err
		}

		set = append(set, column+" = ?")
		args = append(args, values[f])
	}

	err := w.totalsAroundTx(ctx, tx, table, []string{id}, fields, func() error {
		_, err := tx.ExecContext(ctx, "UPDATE `"+table+"` SET "+strings.Join(set, ", ")+" WHERE id = ?", append(args, id)...)

		return err
	})

	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && slices.Contains(rejectedValueErrors, mysqlErr.Number) {
		return model.ErrValueRejected
	}

	return err
}

func blank(v any) bool {
	return v == nil || strings.TrimSpace(fmt.Sprint(v)) == ""
}

// sameValue compares a stored value with a worked-out one, numbers by
// their value, as a DECIMAL column gives back 12.50 for 12.5.
func sameValue(stored, v any) bool {
	if stored == nil || v == nil {
		return stored == nil && v == nil
	}

	a, b := fmt.Sprint(stored), fmt.Sprint(v)
	if a == b {
		return true
	}

	x, errX := strconv.ParseFloat(a, 64)
	y, errY := strconv.ParseFloat(b, 64)

	return errX == nil && errY == nil && x == y
}

// lineParentsTx gives each placed line's parent.
func lineParentsTx(ctx context.Context, tx querier, tableID string, ids []string) (map[string]string, error) {
	parents := map[string]string{}
	for chunk := range slices.Chunk(ids, lineBatch) {
		rows, err := tx.QueryContext(ctx, `SELECT row_id, parent_id FROM workspace_line_positions
			WHERE table_id = ? AND row_id IN (`+sqlPlaceholders(len(chunk))+`)`, append([]any{tableID}, toInterfaceSlice(chunk)...)...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var id, parent string
			if err := rows.Scan(&id, &parent); err != nil {
				rows.Close()
				return nil, err
			}

			parents[id] = parent
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return parents, nil
}

// lineValuesTx reads a field of a parent's live lines. Their places and
// their values are read apart, as the lines table may not share the
// system tables' collation.
func (d *docSave) lineValuesTx(ctx context.Context, tx *sql.Tx, linesTableID, parentID, field string) ([]any, error) {
	t, err := d.table(ctx, tx, linesTableID)
	if err != nil || t == nil {
		return nil, err
	}

	column, err := quoteIdent(field)
	if err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `SELECT row_id FROM workspace_line_positions WHERE table_id = ? AND parent_id = ?`, linesTableID, parentID)
	if err != nil {
		return nil, err
	}

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}

		ids = append(ids, id)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	values := make([]any, 0, len(ids))
	for chunk := range slices.Chunk(ids, lineBatch) {
		rows, err := tx.QueryContext(ctx, "SELECT "+column+" FROM `"+t.name+"` WHERE id IN ("+sqlPlaceholders(len(chunk))+
			") AND (deleted_at IS NULL OR deleted_at = 0)", toInterfaceSlice(chunk)...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var v sql.NullString
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return nil, err
			}

			if v.Valid {
				values = append(values, v.String)
			} else {
				values = append(values, nil)
			}
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return values, nil
}

// fetchValueTx reads the column of the record a row picks in the rule's
// link field, or of the option it picks in a dropdown; ok is false when it
// picks none.
func fetchValueTx(ctx context.Context, tx *sql.Tx, tableID, id string, f model.TableFetchRule) (any, bool, error) {
	var junction, junctionID, targetTable, own string
	var dropdown bool
	err := tx.QueryRowContext(ctx, `SELECT l.name, l.id, t.name, o.name, COALESCE(l.single_select, 0) FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id
		JOIN workspace_tables t ON t.id = l.parent_table_id
		JOIN workspace_tables o ON o.id = r.table_id
		WHERE r.table_id = ? AND r.table_name = ? AND (r.deleted_at IS NULL OR r.deleted_at = 0)
		ORDER BY r.created_at DESC LIMIT 1`, tableID, f.LinkField).Scan(&junction, &junctionID, &targetTable, &own, &dropdown)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	if err := checkIdents(junction, targetTable, own); err != nil {
		return nil, false, err
	}

	column, err := quoteIdent(f.Col)
	if err != nil {
		return nil, false, err
	}

	// Read apart, as two per-workspace tables may not share a collation.
	var picked string
	if dropdown {
		var field string
		if field, err = quoteIdent(f.LinkField); err != nil {
			return nil, false, err
		}

		targetTable = junction
		err = tx.QueryRowContext(ctx, "SELECT COALESCE("+field+", '') FROM `"+own+"` WHERE id = ?", id).Scan(&picked)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT parent_table_item_id FROM `"+junction+"` WHERE table_item_id = ? AND parent_table_id = ? ORDER BY id LIMIT 1",
			id, junctionID).Scan(&picked)
	}

	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	var v sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT "+column+" FROM `"+targetTable+"` WHERE id = ?", picked).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	if !v.Valid {
		return nil, true, nil
	}

	return v.String, true, nil
}

// nameTx is the name the table's rule gives a row that has none, when the
// row is added or the field it is named from changes: the field's value, or
// the name of the record the field picks; "" for none.
func (d *docSave) nameTx(ctx context.Context, tx *sql.Tx, t *docTable, id string, row map[string]any, fields map[string]bool, set map[string]any) (string, error) {
	r := t.rules.NameFrom
	if r == nil || r.Field == "" || !blank(row["name"]) {
		return "", nil
	}

	if _, worked := set[r.Field]; !d.added[t.id+"/"+id] && !fields[r.Field] && !worked {
		return "", nil
	}

	picked, ok, err := fetchValueTx(ctx, tx, t.id, id, model.TableFetchRule{LinkField: r.Field, Col: "name"})
	if err != nil {
		return "", err
	}

	if !ok {
		picked = row[r.Field]
	}

	switch v := picked.(type) {
	case nil:
		return "", nil
	case []byte:
		return strings.TrimSpace(string(v)), nil
	case time.Time:
		return v.Format(time.DateOnly), nil
	default:
		return strings.TrimSpace(fmt.Sprint(v)), nil
	}
}

// takeNumberTx takes the next free number from the table's counter. The
// document save and an app submission both number rows through it.
func takeNumberTx(ctx context.Context, tx *sql.Tx, t *docTable, n model.TableAutoNumber) (string, error) {
	if model.IsServerKeptColumn(n.Field) {
		return "", nil
	}

	padding := n.Padding
	if padding <= 0 {
		padding = 4
	}

	number := model.AppAutoNumber{Field: n.Field, Prefix: n.Prefix, Padding: padding}

	last, err := lockNumberCounterTx(ctx, tx, t.id, n.Field)
	if err != nil {
		return "", err
	}

	next, err := nextFreeAutoNumberTx(ctx, tx, t.name, number, last)
	if err != nil {
		return "", err
	}

	_, err = tx.ExecContext(ctx, `UPDATE workspace_field_sequences SET current_val = ? WHERE table_id = ? AND field_name = ?`, next, t.id, n.Field)

	return number.Format(next), err
}

// lockNumberCounterTx locks the counter until the commit, so concurrent
// writes number one after another and a rolled-back one takes no number.
func lockNumberCounterTx(ctx context.Context, tx *sql.Tx, tableID, field string) (int64, error) {
	const lock = `SELECT current_val FROM workspace_field_sequences WHERE table_id = ? AND field_name = ? FOR UPDATE`

	// The counter is made only when it is missing: an INSERT IGNORE over an
	// existing one takes a shared lock that two writers then deadlock on.
	var last int64
	err := tx.QueryRowContext(ctx, lock, tableID, field).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO workspace_field_sequences (table_id, field_name) VALUES (?, ?)`, tableID, field); err != nil {
			return 0, err
		}

		err = tx.QueryRowContext(ctx, lock, tableID, field).Scan(&last)
	}

	return last, err
}

// checkRowGuardTx checks again, with the row locked, what the caller
// checked before: that the status a move was allowed from is still the
// row's, and that the field is still not locked.
func (w *workspaceRepository) checkRowGuardTx(ctx context.Context, tx *sql.Tx, tableID, taskID, field string, guard model.RowWriteGuard) error {
	if guard.StatusFrom != nil {
		var tableName string
		if err := tx.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&tableName); err != nil {
			return err
		}

		if err := checkIdents(tableName); err != nil {
			return err
		}

		var status sql.NullString
		err := tx.QueryRowContext(ctx, "SELECT status FROM `"+tableName+"` WHERE id = ? FOR UPDATE", taskID).Scan(&status)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if status.String != *guard.StatusFrom {
			return model.ErrRowChanged
		}
	}

	if !guard.RespectLocks {
		return nil
	}

	var locked int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM workspace_row_locks WHERE table_id = ? AND row_id = ? AND field_name = ? LIMIT 1`,
		tableID, taskID, field).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return err
	}

	return model.ErrFieldLocked
}

func queryIDsTx(ctx context.Context, tx querier, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}

		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// GetLineParents gives the parent of each placed line of a table.
func (w *workspaceRepository) GetLineParents(ctx context.Context, tableID string, rowIDs []string) (map[string]string, error) {
	return lineParentsTx(ctx, w.Db, tableID, rowIDs)
}

// closest is the state of the document that is furthest from a draft.
func closest(states map[string]string, ids []string) string {
	state := model.DocumentDraft
	for _, id := range ids {
		switch states[id] {
		case model.DocumentCancelled:
			return model.DocumentCancelled
		case model.DocumentSubmitted:
			state = model.DocumentSubmitted
		}
	}

	return state
}

// GetDocumentState gives the state of the document a row is, or the one it
// is a line of.
func (w *workspaceRepository) GetDocumentState(ctx context.Context, tableID, rowID string) (*model.DocumentState, error) {
	d := w.newDocSave()
	t, err := d.table(ctx, w.Db, tableID)
	if err != nil || t == nil || !t.isDocument() {
		return &model.DocumentState{}, err
	}

	owners, err := d.ownersTx(ctx, w.Db, tableID, []string{rowID}, map[string][]string{})
	if err != nil {
		return nil, err
	}

	got := &model.DocumentState{Kind: "line", State: model.DocumentDraft}
	if t.isParent() {
		got.Kind = "document"
	} else if len(owners[rowID]) == 0 {
		return &model.DocumentState{Kind: "line"}, nil
	} else {
		got.ParentID = owners[rowID][0]
	}

	states, err := documentStatesTx(ctx, w.Db, owners[rowID])
	if err != nil {
		return nil, err
	}

	got.State = closest(states, owners[rowID])
	if t.isParent() {
		err = w.Db.QueryRowContext(ctx, `SELECT changed_by, changed_at FROM workspace_document_states WHERE row_id = ?`, rowID).Scan(&got.ChangedBy, &got.ChangedAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}

		if got.AmendedFrom, got.AmendedBy, err = w.amendmentsOfTx(ctx, w.Db, t.name, rowID); err != nil {
			return nil, err
		}
	}

	return got, nil
}

// ClosedDocumentRows gives the state of each of the rows that is, or is a
// line of, a submitted or cancelled document; the others are left out.
func (w *workspaceRepository) ClosedDocumentRows(ctx context.Context, tableID string, rowIDs []string) (map[string]string, error) {
	d := w.newDocSave()
	t, err := d.table(ctx, w.Db, tableID)
	if err != nil || t == nil || !t.isDocument() || len(rowIDs) == 0 {
		return map[string]string{}, err
	}

	owners, err := d.ownersTx(ctx, w.Db, tableID, rowIDs, map[string][]string{})
	if err != nil {
		return nil, err
	}

	var docs []string
	for _, ids := range owners {
		docs = append(docs, ids...)
	}

	states, err := documentStatesTx(ctx, w.Db, docs)
	if err != nil {
		return nil, err
	}

	closed := map[string]string{}
	for _, id := range rowIDs {
		if state := closest(states, owners[id]); state != model.DocumentDraft {
			closed[id] = state
		}
	}

	return closed, nil
}

// SetDocumentState moves a document on as the document rules allow from the
// state it is in once locked, and keeps the move in its history. A submit
// works the document out once more, so it closes with the values its rules
// give.
func (w *workspaceRepository) SetDocumentState(ctx context.Context, tableID, rowID, to, userID string) (*model.DocumentState, error) {
	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	d := w.newDocSave()
	d.by = userID
	t, err := d.table(ctx, tx, tableID)
	if err != nil {
		return nil, err
	}

	if t == nil || !t.isParent() {
		return nil, model.ErrNotADocument
	}

	d.skipClosed = true
	if err := d.lockTx(ctx, tx, rowRef{tableID, []string{rowID}}); err != nil {
		return nil, err
	}

	row, err := w.SelectTaskByIDTx(tx, t.name, rowID)
	if err != nil {
		return nil, err
	}

	if row == nil {
		return nil, sql.ErrNoRows
	}

	if deleted, _ := strconv.ParseInt(fmt.Sprint((*row)["deleted_at"]), 10, 64); deleted > 0 {
		return nil, sql.ErrNoRows
	}

	states, err := documentStatesTx(ctx, tx, []string{rowID})
	if err != nil {
		return nil, err
	}

	if w.documentRules == nil {
		return nil, model.ErrDocumentStateMove
	}

	activity, err := w.documentRules.MoveDocument(cmp.Or(states[rowID], model.DocumentDraft), to, d.closed[rowID])
	if err != nil {
		return nil, err
	}

	if to == model.DocumentSubmitted {
		if err := d.touch(ctx, tx, tableID, rowID); err != nil {
			return nil, err
		}

		if err := d.finishTx(ctx, tx); err != nil {
			return nil, err
		}
	}

	got := &model.DocumentState{Kind: "document", State: to, ChangedBy: userID}
	if err := tx.QueryRowContext(ctx, `SELECT UNIX_TIMESTAMP()`).Scan(&got.ChangedAt); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_document_states (row_id, table_id, state, changed_by, changed_at) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE state = VALUES(state), changed_by = VALUES(changed_by), changed_at = VALUES(changed_at)`,
		rowID, tableID, to, userID, got.ChangedAt); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO activity (id, app, type, user_id, affected_user, item_id, parent_id, parameters, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, '{}', ?)`,
		model.NewID(), model.AppProjects, activity, userID, userID, rowID, tableID, got.ChangedAt); err != nil {
		return nil, err
	}

	return got, tx.Commit()
}

// RefreshStoredValues works the calculated fields named in fields out again
// for a batch of a table's live rows, in id order after the row after, and
// writes the values that changed in one transaction. Rows of a submitted or
// cancelled document keep theirs. A parent whose lines changed is saved
// again, so its totals follow.
func (w *workspaceRepository) RefreshStoredValues(ctx context.Context, tableID string, fields []string, after string, limit int) (string, error) {
	rules := w.documentRules
	if rules == nil || len(fields) == 0 {
		return "", nil
	}

	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return "", err
	}

	defer tx.Rollback()

	ctx = withTx(ctx, tx)
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&name); err != nil {
		return "", err
	}

	if err := checkIdents(name); err != nil {
		return "", err
	}

	ids, err := queryIDsTx(ctx, tx, "SELECT id FROM `"+name+"` WHERE id > ? AND (deleted_at IS NULL OR deleted_at = 0) ORDER BY id LIMIT ?", after, limit)
	if err != nil || len(ids) == 0 {
		return "", err
	}

	if err := w.storeAgainTx(ctx, tx, tableID, name, fields, ids, 0); err != nil {
		return "", err
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}

	return ids[len(ids)-1], nil
}

// storeAgainTx works the calculated fields named in fields out again for
// the live rows of ids, a batch of the table name, and writes the values
// that changed, but in rows of a submitted or cancelled document.
func (w *workspaceRepository) storeAgainTx(ctx context.Context, tx *sql.Tx, tableID, name string, fields, ids []string, depth int) error {
	rules := w.documentRules
	ctx = withTx(ctx, tx)
	d := w.newDocSave()
	d.skipClosed = true
	d.depth = depth
	d.auto.off = true
	if err := d.lockTx(ctx, tx, rowRef{tableID, ids}); err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, "SELECT * FROM `"+name+"` WHERE id IN ("+sqlPlaceholders(len(ids))+") AND (deleted_at IS NULL OR deleted_at = 0) ORDER BY id FOR UPDATE",
		toInterfaceSlice(ids)...)
	if err != nil {
		return err
	}

	stored, err := scanRowsToMaps(rows)
	rows.Close()
	if err != nil {
		return err
	}

	calculated := rules.Calculate(ctx, tableID, stored)

	worked := make([]map[string]any, len(stored))
	for i, row := range stored {
		worked[i] = maps.Clone(row)
		for field, v := range calculated[i] {
			worked[i][field] = v
		}
	}

	days := setDays(ctx, rules, d.tables[tableID], worked)
	if t := d.tables[tableID]; t != nil && len(t.rules.SetFields) > 0 {
		for i := range worked {
			maps.Copy(worked[i], days[i])
		}

		calculated = rules.Calculate(ctx, tableID, worked)
	}

	changes := map[string]map[string]any{}
	for i, row := range stored {
		id := fmt.Sprint(row["id"])
		if d.closed[id] {
			continue
		}

		for _, field := range fields {
			text, ok := calculated[i][field]
			var v any = text
			same := ok && sameValue(row[field], v)
			if day, isDay := days[i][field]; isDay {
				v, ok, same = day, true, sameDay(row[field], day)
			}

			if !ok || same {
				continue
			}

			if changes[field] == nil {
				changes[field] = map[string]any{}
			}

			changes[field][id] = v
		}
	}

	changed := map[string][]string{}
	for _, field := range slices.Sorted(maps.Keys(changes)) {
		if err := w.updateColumnTx(ctx, tx, name, field, changes[field]); err != nil {
			return err
		}

		for id := range changes[field] {
			changed[id] = append(changed[id], field)
		}
	}

	for _, id := range slices.Sorted(maps.Keys(changed)) {
		if err := d.noteReaders(ctx, tx, tableID, id, changed[id], false); err != nil {
			return err
		}
	}

	if err := d.saveParentsTx(ctx, tx, tableID, slices.Sorted(maps.Keys(changed))); err != nil {
		return err
	}

	return d.storeReadersTx(ctx, tx)
}

// GetCalculatedTableIDs lists the live tables that have a calculated field.
func (w *workspaceRepository) GetCalculatedTableIDs(ctx context.Context) ([]string, error) {
	return queryIDsTx(ctx, w.Db, `SELECT DISTINCT f.table_id FROM workspace_fields f
		JOIN workspace_tables t ON t.id = f.table_id AND (t.deleted_at IS NULL OR t.deleted_at = 0)
		WHERE f.field_type = 'calculations' AND f.deleted_at = 0 ORDER BY f.table_id`)
}

// setDays works out the days a table's set-field rules give its rows; a
// table without such rules gives each row none.
func setDays(ctx context.Context, rules model.DocumentRules, t *docTable, rows []map[string]any) []map[string]any {
	if t == nil || len(t.rules.SetFields) == 0 {
		return make([]map[string]any, len(rows))
	}

	return rules.SetFields(ctx, t.id, t.rules.SetFields, rows)
}

// sameDay compares a stored DATE with a worked-out day or nil.
func sameDay(stored, day any) bool {
	if t, ok := stored.(time.Time); ok {
		stored = t.Format(time.DateOnly)
	}

	if blank(stored) || blank(day) {
		return blank(stored) && blank(day)
	}

	return strings.HasPrefix(fmt.Sprint(stored), fmt.Sprint(day))
}

// saveParentsTx saves the parents of a table's lines again.
func (d *docSave) saveParentsTx(ctx context.Context, tx *sql.Tx, tableID string, lines []string) error {
	t := d.tables[tableID]
	if t == nil || t.linesOf == "" || len(lines) == 0 {
		return nil
	}

	if _, err := d.table(ctx, tx, t.linesOf); err != nil {
		return err
	}

	parents, err := lineParentsTx(ctx, tx, tableID, lines)
	if err != nil {
		return err
	}

	for _, parent := range slices.Sorted(maps.Values(parents)) {
		if err := d.touch(ctx, tx, t.linesOf, parent); err != nil {
			return err
		}
	}

	return d.finishTx(ctx, tx)
}

// updateColumnTx sets one column of many rows, each to its own value, in
// one statement.
func (w *workspaceRepository) updateColumnTx(ctx context.Context, tx *sql.Tx, table, field string, values map[string]any) error {
	column, err := quoteIdent(field)
	if err != nil {
		return err
	}

	ids := slices.Sorted(maps.Keys(values))
	cases := strings.Repeat(" WHEN ? THEN ?", len(ids))
	args := make([]any, 0, 3*len(ids))
	for _, id := range ids {
		args = append(args, id, values[id])
	}

	args = append(args, toInterfaceSlice(ids)...)
	err = w.totalsAroundTx(ctx, tx, table, ids, []string{field}, func() error {
		_, err := tx.ExecContext(ctx, "UPDATE `"+table+"` SET "+column+" = CASE id"+cases+" END WHERE id IN ("+sqlPlaceholders(len(ids))+")", args...)

		return err
	})

	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && slices.Contains(rejectedValueErrors, mysqlErr.Number) {
		return model.ErrValueRejected
	}

	return err
}
