// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// documentRules is the one engine a document's save works its calculated
// fields and totals out with, the App Builder's, so a row saved from the
// Grid stores what an app submission of it would. The browser only
// previews.
type documentRules struct {
	a *App
}

func (r documentRules) Total(op string, values []any) string {
	nums := make([]float64, len(values))
	for i, v := range values {
		if v != nil {
			nums[i] = toFloatValue(fmt.Sprint(v))
		}
	}

	total := math.Round(reduceAggregateValues(op, nums)*100) / 100

	return strconv.FormatFloat(total, 'f', -1, 64)
}

// Calculate works each row's calculated fields out from the row as saved,
// read as an app's calculation reads its answers: a number as its column
// stores it and a select field by its option's name. A calculation may read
// another, so they are worked out twice. Rollups and lookups are read as
// someone who sees every row and field reads them, and given too. Reads hide
// them, and what reads them, from members the field they read is hidden
// from.
func (r documentRules) Calculate(ctx context.Context, tableID string, rows []map[string]any) []map[string]string {
	out := make([]map[string]string, len(rows))
	for i := range out {
		out[i] = map[string]string{}
	}

	engine := r.a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return out
	}

	if len(engine.rollups) > 0 {
		filled := make([]map[string]any, len(rows))
		for i, row := range rows {
			filled[i] = maps.Clone(row)
		}

		r.a.fillRollups(withFreshRollups(ctx), tableID, engine.rollups, filled)
		rows = filled
	}

	for i, row := range rows {
		out[i] = engine.work(row)
		for _, l := range engine.rollups {
			if v, ok := row[l.name].(string); ok {
				out[i][l.name] = v
			}
		}
	}

	return out
}

func (r documentRules) RowFormulas(ctx context.Context, tableID string) []string {
	return r.a.rowFormulasOf(ctx, tableID)
}

// SetFields works each row's set-field rules out with the engine its
// calculations use, from the row with its calculations worked out.
func (r documentRules) SetFields(ctx context.Context, tableID string, rules []model.TableSetField, rows []map[string]any) []map[string]any {
	out := make([]map[string]any, len(rows))
	engine := r.a.setFieldsEngine(ctx, tableID, rules)
	for i, row := range rows {
		var results map[string]any
		if engine != nil {
			_, results = engine.run(row, engine.input(row))
		}

		out[i] = map[string]any{}
		for _, rule := range rules {
			out[i][rule.Field] = ruleDay(results[rule.Field])
		}
	}

	return out
}

// setFieldsEngine reads a table's set-field rules as calculations named by
// the field each sets.
func (a *App) setFieldsEngine(ctx context.Context, tableID string, rules []model.TableSetField) *tableCalculations {
	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to read a table's fields to work out its set-field rules", "table_id", tableID, "error", err)
		return nil
	}

	c := &tableCalculations{meta: meta, read: map[string]bool{}}
	for _, rule := range rules {
		spec, ok := parseAppFormula(rule.Formula)
		if !ok || spec.Type != "expression" {
			continue
		}

		calc := tableCalculation{name: rule.Field, spec: spec}
		calc.ast, _ = parseAppExpression(spec.Source)
		c.calcs = append(c.calcs, calc)

		for _, name := range append(slices.Collect(maps.Keys(meta.Fields)), model.SetFieldTargets...) {
			if referencesField(spec, name) {
				c.read[name] = true
			}
		}
	}

	options := a.appOptionNames(ctx)
	var optionsMu sync.Mutex
	c.options = func(linkedID, id string) (string, bool) {
		optionsMu.Lock()
		defer optionsMu.Unlock()

		return options(linkedID, id)
	}

	return c
}

// ruleDay is the day a set-field rule stores: a date, or text that starts
// as a date field's value does, as YYYY-MM-DD; nil for a blank and for
// anything else, which is never stored as a wrong date.
func ruleDay(v any) any {
	t, ok := exprAsDate(v)
	if !ok {
		return nil
	}

	if year := t.In(time.Local).Year(); year < 1000 || year > 9999 {
		return nil
	}

	return exprDateText(t)[:len(time.DateOnly)]
}

// calculationValue is a saved value as an app's answer gives it: text, a
// number as its column keeps it, a day as YYYY-MM-DD.
func calculationValue(v any, fieldType string) any {
	switch val := v.(type) {
	case nil:
		return nil
	case time.Time:
		return val.Format("2006-01-02")
	case []byte:
		v = string(val)
	}

	text := fmt.Sprint(v)
	if fieldType == "number" || fieldType == "decimal" {
		if stored, ok := storedNumber(text, fieldType); ok {
			return stored
		}
	}

	return text
}

// publishDocuments sends again the rows a save worked out besides the one
// written: a line's parent, whose totals follow its lines.
func (a *App) publishDocuments(ctx context.Context, workspaceID, tableID string, rowIDs []string) {
	if a.Server.NotificationHub == nil {
		return
	}

	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules to send its documents", "table_id", tableID, "error", err)
		return
	}

	i := slices.IndexFunc(rules, func(r model.WorkspaceTableRules) bool { return r.TableID == tableID && r.LinesOfTableID != "" })
	if i < 0 {
		return
	}

	parents, err := a.Store.Workspace.GetLineParents(ctx, tableID, rowIDs)
	if err != nil {
		tlog.Warnw("Failed to find the parents of saved lines", "table_id", tableID, "error", err)
		return
	}

	documents := rules[i].LinesOfTableID
	engine := a.tableCalculationsOf(ctx, documents)
	for _, parent := range slices.Compact(slices.Sorted(maps.Values(parents))) {
		a.publishRowChange(ctx, "task_updated", workspaceID, documents, parent, nil)
		a.publishRollupParents(ctx, workspaceID, a.rollupParentsOfDerived(ctx, documents, engine, []string{parent}))
	}
}

// rulesNameRows tells whether the table's rules name a row saved without a
// name, so that one may be added without it.
func (a *App) rulesNameRows(ctx context.Context, tableID string) bool {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules for its names", "table_id", tableID, "error", err)
		return false
	}

	return slices.ContainsFunc(rules, func(r model.WorkspaceTableRules) bool {
		return r.TableID == tableID && r.Rules.NameFrom != nil && r.Rules.NameFrom.Field != ""
	})
}

// keptField is how a document table's rules fill a field in: by numbering,
// by a calculation, or fetched through a link field.
type keptField struct {
	by   string
	from string
}

// keptFields are the fields a document table's rules keep or fetch.
func (a *App) keptFields(ctx context.Context, tableID string) map[string]keptField {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules for its headers", "table_id", tableID, "error", err)
		return nil
	}

	i := slices.IndexFunc(rules, func(r model.WorkspaceTableRules) bool { return r.TableID == tableID })
	if i < 0 {
		return nil
	}

	kept := map[string]keptField{}
	for _, f := range rules[i].Rules.SetFields {
		kept[f.Field] = keptField{by: "calculated"}
	}

	if n := rules[i].Rules.AutoNumber; n != nil && n.Field != "" {
		kept[n.Field] = keptField{by: "numbering"}
	}

	for _, f := range rules[i].Rules.FetchFrom {
		kept[f.Field] = keptField{by: "fetch", from: f.LinkField}
	}

	for _, t := range rules[i].Rules.Totals {
		if slices.ContainsFunc(rules, func(r model.WorkspaceTableRules) bool {
			return r.TableID == t.LinesTableID && r.LinesOfTableID == tableID
		}) {
			kept[t.TargetField] = keptField{by: "calculated"}
		}
	}

	return kept
}

// withKeptFields adds to restricted, read-only, the fields a document
// table's rules keep or fetch, so the grid offers no edit its save would
// refuse.
func (a *App) withKeptFields(ctx context.Context, tableID string, restricted map[string]string) map[string]string {
	return withKept(restricted, a.keptFields(ctx, tableID))
}

func withKept(restricted map[string]string, kept map[string]keptField) map[string]string {
	if len(kept) == 0 {
		return restricted
	}

	merged := maps.Clone(restricted)
	if merged == nil {
		merged = map[string]string{}
	}

	for field := range kept {
		if merged[field] != model.FieldAccessHidden {
			merged[field] = model.FieldAccessReadOnly
		}
	}

	return merged
}

// markKeptHeaders marks headers read-only as markReadOnlyHeaders does, and
// names the rule that fills each kept field in, so the grid gives that as the
// reason rather than the user's role.
func (a *App) markKeptHeaders(ctx context.Context, tableID string, headers []model.WorkspaceHeaders, restricted map[string]string) []model.WorkspaceHeaders {
	kept := a.keptFields(ctx, tableID)
	marked := markReadOnlyHeaders(headers, withKept(restricted, kept))
	if len(kept) == 0 {
		return marked
	}

	marked = slices.Clone(marked)
	for i := range marked {
		if k, ok := kept[marked[i].Name]; ok && marked[i].ReadOnly {
			marked[i].FilledBy, marked[i].FilledFrom = k.by, k.from
		}
	}

	return marked
}

// markLinesParent marks the link of a lines table's rows to their document,
// so the grid shows it fixed on a line that has one, as its save refuses to
// move the line.
func (a *App) markLinesParent(ctx context.Context, tableID string, headers []model.WorkspaceHeaders) []model.WorkspaceHeaders {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules for its headers", "table_id", tableID, "error", err)
		return headers
	}

	i := slices.IndexFunc(rules, func(r model.WorkspaceTableRules) bool {
		return r.TableID == tableID && r.LinesOfTableID != "" && r.LinesLinkField != ""
	})
	if i < 0 {
		return headers
	}

	marked := slices.Clone(headers)
	for j := range marked {
		marked[j].LinesParent = marked[j].Name == rules[i].LinesLinkField
	}

	return marked
}

const (
	refreshBatch = 500
	// refreshBudget is how long a request stores values again itself; a
	// larger table goes on after it has answered.
	refreshBudget = time.Second
)

// refreshStoredValues stores again what the server works out for fields in
// every live row of a table, in batches, and tells the table's viewers once
// done so they read the rows again.
func (a *App) refreshStoredValues(ctx context.Context, workspaceID, tableID string, fields []string) {
	if len(fields) == 0 {
		return
	}

	a.countRefresh(tableID, 1)
	started := time.Now()
	after := ""
	for time.Since(started) < refreshBudget {
		var err error
		if after, err = a.Store.Workspace.RefreshStoredValues(ctx, tableID, fields, after, refreshBatch); err != nil {
			a.countRefresh(tableID, -1)
			tlog.Errorw("Failed to store a table's values again", "table_id", tableID, "fields", fields, "error", err)
			return
		}

		if after == "" {
			a.countRefresh(tableID, -1)
			a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, fields)
			return
		}
	}

	go a.refreshRestOfTable(context.WithoutCancel(ctx), workspaceID, tableID, fields, after)
}

// countRefresh adds by to the refreshes of a table's stored values running.
func (a *App) countRefresh(tableID string, by int64) {
	running, _ := a.rollupRefreshes.LoadOrStore(tableID, &atomic.Int64{})
	running.(*atomic.Int64).Add(by)
}

// refreshingStoredValues is whether a refresh of the table's stored values
// is running, so some of its rows may hold values from before a change.
func (a *App) refreshingStoredValues(tableID string) bool {
	running, ok := a.rollupRefreshes.Load(tableID)

	return ok && running.(*atomic.Int64).Load() > 0
}

func (a *App) refreshRestOfTable(ctx context.Context, workspaceID, tableID string, fields []string, after string) {
	defer a.countRefresh(tableID, -1)
	for after != "" {
		batchCtx, cancel := a.dbCtx(ctx)
		next, err := a.Store.Workspace.RefreshStoredValues(batchCtx, tableID, fields, after, refreshBatch)
		cancel()
		if err != nil {
			tlog.Errorw("Failed to store a table's values again", "table_id", tableID, "fields", fields, "after", after, "error", err)
			return
		}

		after = next
	}

	a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, fields)
}

// StoreRowFormulasOnce stores the row formulas of the rows of every table,
// then the lookups and the row formulas that read them, then the rollups,
// which saves store since. Each step runs once per migration key, beside the
// server, so a new key makes it run again; a run cut short runs again at the
// next start.
func (a *App) StoreRowFormulasOnce() {
	a.runMigration("app_row_formulas_stored_with_blank_dates", func() error {
		return a.storeRowFormulas(context.Background())
	})

	a.runMigration("lookups_of_every_linked_row", func() error {
		return a.storeLookups(context.Background())
	})

	a.runMigration("rollups_stored", func() error {
		return a.storeRollups(context.Background())
	})

	a.markRollupsStored()
}

// markRollupsStored has rollups read as stored once their first storing has
// finished.
func (a *App) markRollupsStored() {
	stored, err := a.Store.Migrations.IsMigrated("rollups_stored")
	if err != nil {
		tlog.Errorw("Failed to check whether the rollups are stored", "error", err)
		return
	}

	a.rollupsStored.Store(stored)
}

// rollupBatch is how many rows the first storing of the rollups stores in
// one transaction.
const rollupBatch = 1000

// storeRollups stores the rollups and lookups of every table's rows, and
// what reads them, which every save stores since, so none is left from
// before it.
func (a *App) storeRollups(ctx context.Context) error {
	started := time.Now()
	tables, err := a.Store.Workspace.GetCalculatedTableIDs(ctx)
	if err != nil {
		return err
	}

	var failed []error
	stored := 0
	for _, tableID := range tables {
		fields := a.rollupsAndReaders(ctx, tableID)
		if len(fields) == 0 {
			continue
		}

		if err := a.ensureTypedColumns(ctx, tableID); err != nil {
			tlog.Warnw("Failed to add a table's typed number columns; a later read tries again", "table_id", tableID, "error", err)
		}

		tableStarted := time.Now()
		batches := 0
		for after := ""; ; batches++ {
			if after, err = a.Store.Workspace.RefreshStoredValues(ctx, tableID, fields, after, rollupBatch); err != nil {
				failed = append(failed, fmt.Errorf("table %s: %w", tableID, err))
				break
			}

			if after == "" {
				a.footers.tableWritten(tableID)
				stored++
				break
			}
		}

		tlog.Infow("Stored a table's rollups", "table_id", tableID, "fields", len(fields), "batches", batches,
			"took", time.Since(tableStarted).Round(time.Millisecond).String())
	}

	tlog.Infow("Stored the rollups of the tables' rows", "tables", stored, "failed", len(failed),
		"took", time.Since(started).Round(time.Millisecond).String())

	return errors.Join(failed...)
}

// rollupsAndReaders names a table's rollups and lookups and the stored
// calculations that read them.
func (a *App) rollupsAndReaders(ctx context.Context, tableID string) []string {
	engine := a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return nil
	}

	stored := a.rowFormulasOf(ctx, tableID)
	var fields []string
	for _, r := range engine.rollups {
		for _, name := range engine.readers(r.name) {
			if slices.Contains(stored, name) && !slices.Contains(fields, name) {
				fields = append(fields, name)
			}
		}
	}

	return fields
}

// storeLookups stores again the lookups of every table and the row formulas
// that read them.
func (a *App) storeLookups(ctx context.Context) error {
	tables, err := a.Store.Workspace.GetCalculatedTableIDs(ctx)
	if err != nil {
		return err
	}

	var failed []error
	for _, tableID := range tables {
		engine := a.tableCalculationsOf(ctx, tableID)
		if engine == nil {
			continue
		}

		stored := a.rowFormulasOf(ctx, tableID)
		var fields []string
		for _, lookup := range engine.lookups() {
			for _, name := range engine.readers(lookup.name) {
				if slices.Contains(stored, name) && !slices.Contains(fields, name) {
					fields = append(fields, name)
				}
			}
		}

		for after := ""; len(fields) > 0; {
			if after, err = a.Store.Workspace.RefreshStoredValues(ctx, tableID, fields, after, refreshBatch); err != nil {
				failed = append(failed, fmt.Errorf("table %s: %w", tableID, err))
				break
			}

			if after == "" {
				a.footers.tableWritten(tableID)
				break
			}
		}
	}

	return errors.Join(failed...)
}

func (a *App) storeRowFormulas(ctx context.Context) error {
	started := time.Now()
	tables, err := a.Store.Workspace.GetCalculatedTableIDs(ctx)
	if err != nil {
		return err
	}

	var failed []error
	stored, columns, batches := 0, 0, 0
	for _, tableID := range tables {
		fields := a.rowFormulasOf(ctx, tableID)
		if len(fields) == 0 {
			continue
		}

		after := ""
		for {
			if after, err = a.Store.Workspace.RefreshStoredValues(ctx, tableID, fields, after, refreshBatch); err != nil {
				failed = append(failed, fmt.Errorf("table %s: %w", tableID, err))

				break
			}

			batches++
			if after == "" {
				break
			}
		}

		a.footers.tableWritten(tableID)

		if err == nil {
			stored++
			columns += len(fields)
		}
	}

	tlog.Infow("Stored the row formulas of the tables' rows", "tables", stored, "columns", columns, "batches", batches,
		"failed", len(failed), "took", time.Since(started).Round(time.Millisecond).String())

	return errors.Join(failed...)
}

// publishStoredValuesRefreshed has the viewers of a table read its rows
// again, and the viewers of the tables whose totals, rollups or lookups read
// it, directly or through others, as what those show may have changed too.
func (a *App) publishStoredValuesRefreshed(ctx context.Context, workspaceID, tableID string, fields []string) {
	a.publishStoredValuesRefreshedTo(ctx, workspaceID, tableID, fields, nil)
}

// publishStoredValuesRefreshedTo is publishStoredValuesRefreshed for only
// onlyUsers, or everyone when it is nil.
func (a *App) publishStoredValuesRefreshedTo(ctx context.Context, workspaceID, tableID string, fields []string, onlyUsers map[string]bool) {
	a.footers.tableWritten(tableID)

	if a.Server.NotificationHub == nil {
		return
	}

	a.publishProjectChange(ctx, projectChange{kind: "stored_values_refreshed", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"fields": fields}, onlyUsers: onlyUsers})

	reached := map[string]bool{tableID: true}
	next := []string{tableID}
	for len(next) > 0 {
		source := next[0]
		next = next[1:]

		for _, dependent := range a.tablesReading(ctx, source) {
			if reached[dependent] {
				continue
			}

			reached[dependent] = true
			next = append(next, dependent)
			a.publishProjectChange(ctx, projectChange{kind: "stored_values_refreshed", workspaceID: workspaceID, tableID: dependent,
				data: map[string]any{"fields": []string{}}, onlyUsers: onlyUsers})
		}
	}
}

// tablesReading lists the tables whose rows show values of tableID's rows:
// the parent its lines total into, and those with rollups or lookups of it.
func (a *App) tablesReading(ctx context.Context, tableID string) []string {
	tables, err := a.Store.Workspace.GetRollupTables(ctx, tableID)
	if err != nil {
		tlog.Warnw("Failed to find the tables whose rollups read a table", "table_id", tableID, "error", err)
	}

	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules to find its parent", "table_id", tableID, "error", err)
	}

	for _, r := range rules {
		if r.TableID == tableID && r.LinesOfTableID != "" && !slices.Contains(tables, r.LinesOfTableID) {
			tables = append(tables, r.LinesOfTableID)
		}
	}

	return tables
}

// readers lists name and the calculations that read it, directly or
// through other calculations.
func (c *tableCalculations) readers(name string) []string {
	names := []string{name}
	for grew := true; grew; {
		grew = false
		for _, f := range c.calcs {
			if slices.Contains(names, f.name) {
				continue
			}

			if slices.ContainsFunc(names, func(n string) bool { return referencesField(f.spec, n) }) {
				names = append(names, f.name)
				grew = true
			}
		}
	}

	return names
}

// setFieldsReading lists the fields a table's set-field rules set from any
// of names.
func (a *App) setFieldsReading(ctx context.Context, tableID string, names []string) []string {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules to store its dates again", "table_id", tableID, "error", err)
		return nil
	}

	var set []string
	for _, r := range rules {
		if r.TableID != tableID {
			continue
		}

		for _, f := range r.Rules.SetFields {
			spec, ok := parseAppFormula(f.Formula)
			if ok && slices.ContainsFunc(names, func(n string) bool { return referencesField(spec, n) }) {
				set = append(set, f.Field)
			}
		}
	}

	return set
}
