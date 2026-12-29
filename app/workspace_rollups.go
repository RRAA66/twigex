// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// tableRollup is a calculated field of a table that comes from linked rows.
type tableRollup struct {
	name string
	spec model.RollupSpec
}

// rollupViewer is who a rollup is worked out for. It counts only the linked
// rows the viewer may see, by the table's row rules.
type rollupViewer struct {
	userID string
	all    bool
	// fresh works every rollup out from the rows it reads, as a save stores
	// what it gives.
	fresh  bool
	load   func() interfaces.WorkspaceAccess
	once   sync.Once
	access interfaces.WorkspaceAccess
}

type rollupViewerKey struct{}

// withRollupViewer says whose view of the linked rows the rollups worked out
// under ctx show. Without one they are left empty, so a path that forgets it
// shows less, not more.
func (a *App) withRollupViewer(ctx context.Context, user model.User, workspaceID string) context.Context {
	return context.WithValue(ctx, rollupViewerKey{}, a.rollupViewerOf(user, workspaceID))
}

func (a *App) rollupViewerOf(user model.User, workspaceID string) *rollupViewer {
	return &rollupViewer{userID: user.ID, load: func() interfaces.WorkspaceAccess {
		return a.resolveAccess(a.buildAccessInput(user, workspaceID))
	}}
}

func withRollupAccess(ctx context.Context, access interfaces.WorkspaceAccess, userID string) context.Context {
	return context.WithValue(ctx, rollupViewerKey{}, &rollupViewer{userID: userID, load: func() interfaces.WorkspaceAccess { return access }})
}

// withEveryRollupRow is for a reader who sees every row: a system admin, or a
// change that is told to each member before their own copy is made.
func withEveryRollupRow(ctx context.Context) context.Context {
	return context.WithValue(ctx, rollupViewerKey{}, &rollupViewer{all: true})
}

// withFreshRollups is withEveryRollupRow for a save, which works each
// rollup out rather than reading what is stored.
func withFreshRollups(ctx context.Context) context.Context {
	return context.WithValue(ctx, rollupViewerKey{}, &rollupViewer{all: true, fresh: true})
}

func (v *rollupViewer) accessOf() interfaces.WorkspaceAccess {
	v.once.Do(func() { v.access = v.load() })

	return v.access
}

// sees reports whether the rollup is worked out for the viewer: whenever there
// is one, even when it reads a field or a table the viewer's roles hide, as a
// field's own visibility decides what the viewer sees.
func (v *rollupViewer) sees(model.RollupSpec) bool {
	return v != nil
}

func (a *App) rollupScope(v *rollupViewer, tableID string) model.SQLFilter {
	if v == nil || v.all {
		return model.SQLFilter{}
	}

	return a.rowScopeFilter(v.accessOf(), v.userID, tableID)
}

// rollupsDiffer reports whether the viewer's rollups could differ from those of
// someone who sees every row.
func (a *App) rollupsDiffer(ctx context.Context, access interfaces.WorkspaceAccess, userID string, rollups []tableRollup) bool {
	v := &rollupViewer{userID: userID, load: func() interfaces.WorkspaceAccess { return access }}
	for _, r := range rollups {
		if !v.sees(r.spec) || a.rollupScope(v, r.spec.TableID).SQL != "" || a.limitsRollup(ctx, v, r) {
			return true
		}
	}

	return false
}

// rollupResult tells what a rollup gives, "number", "date" or "text", from the
// field it reads; it is empty for a field that is not a rollup.
func (a *App) rollupResult(formula *model.FormulaSpec) string {
	if formula == nil || formula.Type != model.FormulaRollup {
		return ""
	}

	spec, ok := formula.Rollup()
	if !ok {
		return ""
	}

	switch spec.Op {
	case "COUNT", "COUNTA", "COUNT_DISTINCT":
		return "number"
	case "JOIN":
		return "text"
	}

	fieldType, err := a.Store.Workspace.GetFieldType(context.Background(), spec.TableID, spec.SourceField)
	if err != nil {
		tlog.Errorw("Failed to read the type of a rollup's field", "table_id", spec.TableID, "field", spec.SourceField, "error", err)
		return ""
	}

	switch {
	case slices.Contains([]string{"number", "decimal", "calculations"}, fieldType):
		return "number"
	case fieldType == "date" && slices.Contains([]string{"MIN", "MAX", "LOOKUP"}, spec.Op):
		return "date"
	}

	return "text"
}

// withRollupSQL gives each rollup header the filters name how the viewer's
// sort and filter work it out. Where a row rule limits the rows it counts,
// it counts only those the viewer sees, as their grid shows it. A rollup is
// left without SQL, so neither may use it, where the viewer may not read
// what it reads, or their scope cannot be written into it: its order would
// show what the viewer cannot see. A calculation over rollups is stored as
// everyone's rollups give it, so where any of them is limited it is given no
// SQL either.
func (a *App) withRollupSQL(ctx context.Context, viewer *rollupViewer, tableID string, headers []model.WorkspaceHeaders, filters model.FilterPayload) {
	used := map[string]bool{}
	for _, s := range filters.Sort {
		used[s.Field] = true
	}

	filtered := map[string]bool{}
	for _, f := range filters.FlatFilters {
		filtered[f.Field] = true
	}

	for _, g := range filters.Groups {
		for _, f := range g.Filters {
			filtered[f.Field] = true
		}
	}

	maps.Copy(used, filtered)

	var limited map[string]bool
	limitedCalcs := func() map[string]bool {
		if limited != nil {
			return limited
		}

		limited = map[string]bool{}
		engine := a.tableCalculationsOf(ctx, tableID)
		if engine == nil {
			return limited
		}

		differs := slices.ContainsFunc(engine.rollups, func(r tableRollup) bool {
			return !viewer.sees(r.spec) || a.rollupScope(viewer, r.spec.TableID).SQL != "" || a.limitsRollup(ctx, viewer, r)
		})
		if differs {
			for _, name := range engine.fromRollups() {
				limited[name] = true
			}
		}

		return limited
	}

	for i := range headers {
		h := &headers[i]
		if h.Formula == nil || !used[h.Name] {
			continue
		}

		if h.Formula.Type != model.FormulaRollup {
			if limitedCalcs()[h.Name] {
				h.Rollup = &model.RollupSQL{}
			}

			continue
		}

		h.Rollup = &model.RollupSQL{}
		spec, ok := h.Formula.Rollup()
		if !ok || !viewer.sees(spec) || a.limitsRollup(ctx, viewer, tableRollup{name: h.Name, spec: spec}) {
			continue
		}

		if !filtered[h.Name] && a.readsStoredRollup(ctx, viewer, tableID, tableRollup{name: h.Name, spec: spec}) {
			if order, ok := storedRollupOrder(a.rollupResult(h.Formula), *h); ok {
				h.Rollup = order
				continue
			}
		}

		scope, ok := inlineScope(a.rollupScope(viewer, spec.TableID))
		if !ok {
			continue
		}

		rollup, err := a.Store.Workspace.GetRollupSQL(ctx, tableID, spec, scope)
		if err != nil {
			tlog.Errorw("Failed to build the SQL of a rollup", "table_id", tableID, "field", h.Name, "error", err)
			continue
		}

		h.Rollup = &rollup
	}
}

// storedRollupOrder orders a sort by a rollup by what its rows store: a
// number by its typed column, which markTypedHeaders found, and the rest by
// its text. False where a number has no typed column yet.
func storedRollupOrder(result string, h model.WorkspaceHeaders) (*model.RollupSQL, bool) {
	if result != "number" {
		return &model.RollupSQL{Expr: "main.`" + h.Name + "`"}, true
	}

	if !h.Typed {
		return nil, false
	}

	typed := "main.`" + model.TypedColumn(h.Name) + "`"

	return &model.RollupSQL{Expr: typed, Number: typed}, true
}

var inlineScopeArg = regexp.MustCompile(`^[A-Za-z0-9 _.:@-]{0,100}$`)

// inlineScope writes a row scope's arguments into its SQL, as a rollup's SQL
// is also an order, which takes none. Only text that cannot end a quoted
// string, such as an id, is written so; any other scope reports false.
func inlineScope(scope model.SQLFilter) (string, bool) {
	if strings.Count(scope.SQL, "?") != len(scope.Args) {
		return "", false
	}

	var b strings.Builder
	i := 0
	for _, r := range scope.SQL {
		if r != '?' {
			b.WriteRune(r)
			continue
		}

		arg, ok := scope.Args[i].(string)
		if !ok || !inlineScopeArg.MatchString(arg) {
			return "", false
		}

		b.WriteString("'" + arg + "'")
		i++
	}

	return b.String(), true
}

// rollupOrder is what buildSortSQL orders each rollup header by: its number,
// else its text, else nothing. A calculation that withRollupSQL gave no SQL
// is ordered by nothing too, as its stored value counts rows the viewer
// cannot see.
func rollupOrder(headers []model.WorkspaceHeaders) map[string]string {
	order := map[string]string{}
	for _, h := range headers {
		if h.Formula == nil || h.Formula.Type != model.FormulaRollup && h.Rollup == nil {
			continue
		}

		order[h.Name] = ""
		if h.Rollup != nil {
			order[h.Name] = cmp.Or(h.Rollup.Number, h.Rollup.Expr)
		}
	}

	return order
}

// withViewerCalculations is withCalculatedValues for rows sent to user, as
// their grid shows them: what is stored counts every linked row.
func (a *App) withViewerCalculations(ctx context.Context, user model.User, workspaceID, tableID string, rows []map[string]any) {
	if len(rows) == 0 {
		return
	}

	ctx = a.withRollupViewer(ctx, user, workspaceID)
	engine := a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return
	}

	if len(engine.rollups) > 0 {
		a.fillRollups(ctx, tableID, engine.rollups, rows)
	}

	for _, row := range rows {
		engine.fill(row)
	}
}

// withViewerCalculatedColumns is withViewerCalculations for rows read with
// only some of their columns: the calculated ones among them are worked out
// from the whole rows.
func (a *App) withViewerCalculatedColumns(ctx context.Context, user model.User, workspaceID, tableID, tableName string, rows []map[string]any) error {
	engine := a.tableCalculationsOf(ctx, tableID)
	if engine == nil || len(rows) == 0 {
		return nil
	}

	var names []string
	for _, r := range engine.rollups {
		names = append(names, r.name)
	}

	for _, c := range engine.calcs {
		names = append(names, c.name)
	}

	names = slices.DeleteFunc(names, func(name string) bool {
		_, read := rows[0][name]
		return !read
	})
	if len(names) == 0 {
		return nil
	}

	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, fmt.Sprint(row["id"]))
	}

	full, err := a.Store.Workspace.GetTasksByIDs(ctx, tableName, ids, model.SQLFilter{})
	if err != nil {
		return err
	}

	a.withViewerCalculations(ctx, user, workspaceID, tableID, full)

	byID := make(map[string]map[string]any, len(full))
	for _, row := range full {
		byID[fmt.Sprint(row["id"])] = row
	}

	for _, row := range rows {
		worked := byID[fmt.Sprint(row["id"])]
		for _, name := range names {
			row[name] = worked[name]
		}
	}

	return nil
}

// fillRollups puts the value of each rollup into rows, which are as the
// database holds them. It reads once per link, however many rollups, and counts a row with nothing linked as the sum or count of nothing.
func (a *App) fillRollups(ctx context.Context, tableID string, rollups []tableRollup, rows []map[string]any) {
	if err := a.readRollups(ctx, tableID, rollups, rows); err != nil {
		tlog.Errorw("Failed to work out a table's rollups", "table_id", tableID, "error", err)
	}
}

// readRollups is fillRollups for a caller that must know the rollups could
// not be read, as their rows are then left without them.
func (a *App) readRollups(ctx context.Context, tableID string, rollups []tableRollup, rows []map[string]any) error {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if id, ok := row["id"].(string); ok && id != "" {
			ids = append(ids, id)
		}
	}

	if len(ids) == 0 {
		return nil
	}

	viewer, _ := ctx.Value(rollupViewerKey{}).(*rollupViewer)
	scope := map[string]model.SQLFilter{}
	var shown []tableRollup
	for _, r := range rollups {
		if !viewer.sees(r.spec) {
			for _, row := range rows {
				row[r.name] = ""
			}

			continue
		}

		scope[r.spec.TableID] = a.rollupScope(viewer, r.spec.TableID)
		shown = append(shown, r)
	}

	if len(shown) == 0 {
		return nil
	}

	var stored []tableRollup
	for _, r := range shown {
		if a.readsStoredRollup(ctx, viewer, tableID, r) && holdStored(rows, r.name) {
			continue
		}

		if !a.limitsRollup(ctx, viewer, r) {
			stored = append(stored, r)
			continue
		}

		values, numeric, err := a.liveRollupValues(ctx, tableID, r, ids, scope[r.spec.TableID])
		if err != nil {
			return err
		}

		for _, row := range rows {
			id, _ := row["id"].(string)
			row[r.name] = rollupText(r.spec.Op, values[id], numeric)
		}
	}

	if len(stored) == 0 {
		return nil
	}

	specs := make([]model.RollupSpec, len(stored))
	for i, r := range stored {
		specs[i] = r.spec
	}

	got, err := a.Store.Workspace.GetRollupValues(ctx, model.RollupQuery{TableID: tableID, Rollups: specs, RowIDs: ids, Scope: scope})
	if err != nil {
		return err
	}

	for i, r := range stored {
		for _, row := range rows {
			id, _ := row["id"].(string)
			row[r.name] = rollupText(r.spec.Op, got[i].Values[id], got[i].Numeric)
		}
	}

	return nil
}

// readsStoredRollup is whether the viewer is shown the rollup as its rows
// store it: every row holds it, no refresh of the table's stored values is
// running, and the viewer's row rules limit neither the rows it reads nor
// what those read. A save works it out.
func (a *App) readsStoredRollup(ctx context.Context, v *rollupViewer, tableID string, r tableRollup) bool {
	if v == nil || v.fresh || !a.rollupsStored.Load() || a.refreshingStoredValues(tableID) {
		return false
	}

	return a.rollupScope(v, r.spec.TableID).SQL == "" && !a.limitsRollup(ctx, v, r)
}

// holdStored is whether each row was read with the field's stored value. A
// row added where no save worked it out holds NULL.
func holdStored(rows []map[string]any, field string) bool {
	for _, row := range rows {
		switch v := row[field].(type) {
		case string:
		case []byte:
			row[field] = string(v)
		default:
			return false
		}
	}

	return true
}

// limitsRollup is whether the rollup's value for the viewer is not what the
// database gives over the stored values it reads: they are a calculation or
// lookup of the read table that reads rows the viewer's row rules limit.
func (a *App) limitsRollup(ctx context.Context, v *rollupViewer, r tableRollup) bool {
	if v == nil || v.all {
		return false
	}

	for _, tableID := range a.rollupSourceTables(ctx, r) {
		if a.rollupScope(v, tableID).SQL != "" {
			return true
		}
	}

	return false
}

type keptRollupSources struct {
	generation int64
	tables     []string
}

// rollupSourceTables names the tables whose rows the rollup's source field
// reads through the rollups and lookups of the table it is in, and the
// tables theirs read in turn. It is kept until a field changes.
func (a *App) rollupSourceTables(ctx context.Context, r tableRollup) []string {
	if r.spec.SourceField == "" {
		return nil
	}

	key := r.spec.TableID + "|" + r.spec.SourceField
	generation := a.rowFormulasGeneration.Load()
	if kept, ok := a.rollupSources.Load(key); ok && kept.(keptRollupSources).generation == generation {
		return kept.(keptRollupSources).tables
	}

	tables := a.findRollupSourceTables(ctx, r, map[string]bool{})
	a.rollupSources.Store(key, keptRollupSources{generation: generation, tables: tables})

	return tables
}

func (a *App) findRollupSourceTables(ctx context.Context, r tableRollup, seen map[string]bool) []string {
	key := r.spec.TableID + "|" + r.spec.SourceField
	if r.spec.SourceField == "" || seen[key] {
		return nil
	}

	seen[key] = true
	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, r.spec.TableID)
	if err != nil || meta == nil {
		return nil
	}

	source := a.calculationsFrom(ctx, r.spec.TableID, meta)
	if source == nil {
		return nil
	}

	var tables []string
	for _, read := range source.rollupsRead(r.spec.SourceField) {
		tables = append(tables, read.spec.TableID)
		tables = append(tables, a.findRollupSourceTables(ctx, read, seen)...)
	}

	return tables
}

type liveRollupDepthKey struct{}

// maxLiveRollupDepth is how many rollups deep a rollup is worked out from
// the rows it reads; a deeper one is left empty rather than read from what is
// stored.
const maxLiveRollupDepth = 4

// liveRollupValues works the rollup out for rowIDs from the rows it reads,
// within scope, their source field worked out for the viewer under ctx as
// their own grid would show it. It gives the values by row as the database
// would, and whether they are numbers.
func (a *App) liveRollupValues(ctx context.Context, tableID string, r tableRollup, rowIDs []string, scope model.SQLFilter) (map[string]string, bool, error) {
	depth, _ := ctx.Value(liveRollupDepthKey{}).(int)
	if depth >= maxLiveRollupDepth {
		return map[string]string{}, false, nil
	}

	ctx = context.WithValue(ctx, liveRollupDepthKey{}, depth+1)
	source := a.tableCalculationsOf(ctx, r.spec.TableID)
	if source == nil {
		return map[string]string{}, false, nil
	}

	fieldType := source.meta.Fields[r.spec.SourceField].FieldType
	numeric := r.spec.Op != "LOOKUP" && slices.Contains([]string{"number", "decimal", "calculations"}, fieldType)

	linked, err := a.Store.Workspace.GetRollupRows(ctx, model.RollupQuery{TableID: tableID, Rollups: []model.RollupSpec{r.spec}, RowIDs: rowIDs,
		Scope: map[string]model.SQLFilter{r.spec.TableID: scope}})
	if err != nil {
		return nil, false, err
	}

	var sourceIDs []string
	for _, ids := range linked {
		sourceIDs = append(sourceIDs, ids...)
	}

	slices.Sort(sourceIDs)
	sourceIDs = slices.Compact(sourceIDs)

	sourceTable, err := a.Store.Workspace.GetTableName(r.spec.TableID)
	if err != nil {
		return nil, false, err
	}

	values := make(map[string]any, len(sourceIDs))
	for chunk := range slices.Chunk(sourceIDs, footerRollupRows) {
		rows, err := a.Store.Workspace.GetTasksByIDs(ctx, sourceTable, chunk, model.SQLFilter{})
		if err != nil {
			return nil, false, err
		}

		if len(source.rollups) > 0 {
			if err := source.fillRollups(rows); err != nil {
				return nil, false, err
			}
		}

		for _, row := range rows {
			source.fill(row)
			values[fmt.Sprint(row["id"])] = row[r.spec.SourceField]
		}
	}

	out := make(map[string]string, len(linked))
	for owner, ids := range linked {
		read := make([]any, 0, len(ids))
		for _, id := range ids {
			if v, ok := values[id]; ok {
				read = append(read, v)
			}
		}

		if value, ok := aggregateRollup(r.spec.Op, read, numeric); ok {
			out[owner] = value
		}
	}

	return out, numeric, nil
}

// aggregateRollup works a rollup out from the values of the rows it reads, in
// id order, as rollupAggregate's SQL does; false where the SQL gives NULL.
func aggregateRollup(op string, values []any, numeric bool) (string, bool) {
	var filled []string
	for _, v := range values {
		if v == nil {
			continue
		}

		if text := fmt.Sprint(v); text != "" {
			filled = append(filled, text)
		}
	}

	if op == "LOOKUP" && len(values) > 1 {
		op = "JOIN"
	}

	switch op {
	case "COUNT":
		return strconv.Itoa(len(values)), true
	case "COUNTA":
		return strconv.Itoa(len(filled)), true
	case "COUNT_DISTINCT":
		distinct := map[string]bool{}
		for _, text := range filled {
			distinct[strings.ToLower(text)] = true
		}

		return strconv.Itoa(len(distinct)), true
	case "JOIN":
		if len(filled) == 0 {
			return "", false
		}

		slices.SortStableFunc(filled, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
		joined := []rune(strings.Join(filled, ", "))

		return string(joined[:min(len(joined), rollupJoinLength)]), true
	}

	if !numeric {
		var texts []string
		for _, v := range values {
			if v != nil {
				texts = append(texts, fmt.Sprint(v))
			}
		}

		if len(texts) == 0 {
			return "", false
		}

		pick := slices.MinFunc(texts, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
		if op == "MAX" {
			pick = slices.MaxFunc(texts, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
		}

		return pick, true
	}

	if len(filled) == 0 {
		return "", false
	}

	numbers := make([]float64, len(filled))
	for i, text := range filled {
		numbers[i] = castNumber(text)
	}

	var result float64
	switch op {
	case "MIN":
		result = slices.Min(numbers)
	case "MAX":
		result = slices.Max(numbers)
	default:
		for _, n := range numbers {
			result += n
		}

		if op == "AVERAGE" {
			result /= float64(len(numbers))
		}
	}

	return strconv.FormatFloat(result, 'f', -1, 64), true
}

var castNumberPattern = regexp.MustCompile(`^\s*[-+]?([0-9]+([.][0-9]*)?|[.][0-9]+)`)

// castNumber reads text as the database casts it to a decimal: the number it
// starts with, else 0.
func castNumber(text string) float64 {
	n, _ := strconv.ParseFloat(strings.TrimSpace(castNumberPattern.FindString(text)), 64)

	return n
}

// rollupJoinLength is the most characters a JOIN rollup shows, as the store
// cuts it.
const rollupJoinLength = 1000

// maxRollupPushes is how many rows of one table a change sends again for
// their rollups; a change that reaches more, such as a customer's name read
// by every invoice, has the table's viewers read its rows again instead.
const maxRollupPushes = 50

// rollupParentsOf finds, by table, the rows whose rollups read rowIDs of
// tableID as the links stand now. Ask before a change as well as after, as a
// row taken out of a link or deleted is found only before.
func (a *App) rollupParentsOf(ctx context.Context, tableID string, rowIDs []string) map[string][]string {
	if a.Server.NotificationHub == nil {
		return nil
	}

	parents, err := a.Store.Workspace.GetRollupParents(ctx, tableID, rowIDs)
	if err != nil {
		tlog.Warnw("Failed to find the rows whose rollups a change affects", "table_id", tableID, "error", err)
		return nil
	}

	return parents
}

// storedRows reads rows of a table as the database holds them, which is what
// another table's rollups and lookups of them read.
func (a *App) storedRows(ctx context.Context, tableID string, rowIDs []string) map[string]map[string]any {
	if a.Server.NotificationHub == nil || len(rowIDs) == 0 {
		return nil
	}

	tableName, _, err := a.Store.Workspace.GetTableMeta(tableID)
	if err != nil {
		tlog.Warnw("Failed to read the table of changed rows", "table_id", tableID, "error", err)
		return nil
	}

	rows := make(map[string]map[string]any, len(rowIDs))
	for _, id := range rowIDs {
		row, err := a.Store.Workspace.GetTableRowByID(tableName, id)
		if err != nil {
			tlog.Warnw("Failed to read a changed row", "table_id", tableID, "row_id", id, "error", err)
			continue
		}

		rows[id] = row
	}

	return rows
}

// rollupParentsOfChanged finds the rows whose rollups or lookups read a value
// of the given rows that differs from before, as storedRows gave them. A row
// that only gained or lost a link, such as a product a new line names, keeps
// every value its other readers show, so they are not sent again.
func (a *App) rollupParentsOfChanged(ctx context.Context, tableID string, before map[string]map[string]any) map[string][]string {
	if len(before) == 0 {
		return nil
	}

	ids := slices.Collect(maps.Keys(before))
	var changed []string
	for id, now := range a.storedRows(ctx, tableID, ids) {
		for field, value := range now {
			if !slices.Contains(changed, field) && !reflect.DeepEqual(before[id][field], value) {
				changed = append(changed, field)
			}
		}
	}

	if len(changed) == 0 {
		return nil
	}

	parents, err := a.Store.Workspace.GetRollupParentsReading(ctx, tableID, ids, changed)
	if err != nil {
		tlog.Warnw("Failed to find the rows whose rollups a change affects", "table_id", tableID, "error", err)
		return nil
	}

	return parents
}

// publishRollupParents sends again the rows whose rollups a change affected,
// each with the values every member may see. A row whose stored lookups or
// calculations over rollups the change wrote again sends the rows whose
// rollups read it too.
func (a *App) publishRollupParents(ctx context.Context, workspaceID string, parents ...map[string][]string) {
	a.publishRollupParentsTo(ctx, workspaceID, nil, parents...)
}

// publishRollupParentsTo is publishRollupParents for only onlyUsers, or
// everyone when it is nil.
func (a *App) publishRollupParentsTo(ctx context.Context, workspaceID string, onlyUsers map[string]bool, parents ...map[string][]string) {
	ctx = withPublishAccess(ctx)
	merged := map[string][]string{}
	seen := map[string]map[string]bool{}
	add := func(byTable map[string][]string) {
		for tableID, ids := range byTable {
			if seen[tableID] == nil {
				seen[tableID] = map[string]bool{}
			}

			for _, id := range ids {
				if !seen[tableID][id] {
					seen[tableID][id] = true
					merged[tableID] = append(merged[tableID], id)
				}
			}
		}
	}

	for _, byTable := range parents {
		add(byTable)
	}

	for _, tableID := range slices.Sorted(maps.Keys(merged)) {
		if engine := a.tableCalculationsOf(ctx, tableID); engine != nil && (len(engine.lookups()) > 0 || len(engine.fromRollups()) > 0) {
			add(a.rollupParentsOfDerived(ctx, tableID, engine, merged[tableID]))
		}
	}

	for tableID, ids := range merged {
		if len(ids) > maxRollupPushes {
			a.publishStoredValuesRefreshedTo(ctx, workspaceID, tableID, nil, onlyUsers)
			continue
		}

		for _, id := range ids {
			a.publishRowChange(ctx, "task_updated", workspaceID, tableID, id, onlyUsers)
		}
	}
}

// rollupParentsOfDerived finds the rows whose rollups or lookups read a field
// of the given rows that a change to their linked rows may write again: a
// calculation, rollup or lookup, or a field the table's rules keep. A row
// that reads only what people type there, such as a name, shows nothing new.
func (a *App) rollupParentsOfDerived(ctx context.Context, tableID string, engine *tableCalculations, rowIDs []string) map[string][]string {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read the rules of a table whose rollups a change affects", "table_id", tableID, "error", err)
		return a.rollupParentsOf(ctx, tableID, rowIDs)
	}

	var fields []string
	if engine != nil {
		for _, f := range engine.calcs {
			fields = append(fields, f.name)
		}

		for _, r := range engine.rollups {
			fields = append(fields, r.name)
		}
	}

	for _, r := range rules {
		if r.TableID != tableID {
			continue
		}

		for _, total := range r.Rules.Totals {
			fields = append(fields, total.TargetField)
		}

		for _, fetch := range r.Rules.FetchFrom {
			fields = append(fields, fetch.Field)
		}

		for _, set := range r.Rules.SetFields {
			fields = append(fields, set.Field)
		}

		if r.Rules.NameFrom != nil {
			fields = append(fields, "name")
		}
	}

	parents, err := a.Store.Workspace.GetRollupParentsReading(ctx, tableID, rowIDs, fields)
	if err != nil {
		tlog.Warnw("Failed to find the rows whose rollups a change affects", "table_id", tableID, "error", err)
		return nil
	}

	return parents
}

// rollupText shows a rollup's value: a number to two decimals at most, a SUM
// or count of no rows as 0, and nothing for the rest.
func rollupText(op, value string, numeric bool) string {
	if value == "" {
		if op == "SUM" || op == "COUNT" || op == "COUNTA" || op == "COUNT_DISTINCT" {
			return "0"
		}

		return ""
	}

	if n, err := strconv.ParseFloat(value, 64); err == nil && numeric && op != "LOOKUP" {
		return jsNumber(roundDecimals(n, 2, math.Round))
	}

	return value
}

// rollupNumber reads a rollup's text as a number for a total; a date or text
// is not one.
func rollupNumber(v any) (float64, bool) {
	text, ok := v.(string)
	if !ok {
		return 0, false
	}

	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)

	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

// GetRollupSources lists what a rollup column of the table can be built from.
func (a *App) GetRollupSources(ctx context.Context, workspaceID, tableID string, user model.User) ([]model.RollupSource, *model.AppError) {
	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionEditFields, model.PermissionEditFields) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	sources, err := a.Store.Workspace.GetRollupSources(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to read what a rollup can use", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.rollup_sources_failed", http.StatusInternalServerError)
	}

	visible := []model.RollupSource{}
	for _, source := range sources {
		if !a.canReadTable(ctx, user, workspaceID, source.TableID) {
			continue
		}

		hidden := a.hiddenFieldsFor(user, workspaceID, source.TableID)
		source.Fields = slices.DeleteFunc(source.Fields, func(f model.RollupField) bool { return hidden[f.Name] })
		visible = append(visible, source)
	}

	return visible, nil
}

// checkRollupFormula refuses a rollup that reads a link or field the tables
// do not have, or a table of another workspace.
func (a *App) checkRollupFormula(ctx context.Context, workspaceID, tableID string, formula *model.FormulaSpec) *model.AppError {
	spec, ok := formula.Rollup()
	if !ok {
		return nil
	}

	invalid := model.NewAppError("workspace.field_formula_invalid", http.StatusBadRequest)
	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, spec.TableID); appErr != nil {
		return invalid
	}

	sources, err := a.Store.Workspace.GetRollupSources(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to check a rollup", "table_id", tableID, "error", err)
		return model.NewAppError("workspace.field_formula_update_failed", http.StatusInternalServerError)
	}

	for _, s := range sources {
		if s.TableID != spec.TableID || s.LinkField != spec.LinkField || s.Lookup != (spec.Op == "LOOKUP") {
			continue
		}

		for _, f := range s.Fields {
			if f.Name == spec.SourceField {
				return nil
			}
		}

		if spec.Op == "COUNT" {
			return nil
		}
	}

	return invalid
}
