// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// footerColumn is one column's footer as it is worked out. The grid's footer
// adds up a row's result as the cell shows it, and an aggregate column applies
// its own function to those results, as columnTotal in formulas.js does.
type footerColumn struct {
	name string
	// fn is how the rows' numbers combine: SUM, AVERAGE, MIN or MAX.
	fn string
	// ratio is a DIVIDE column: ratios of rows do not add up to the ratio of
	// the whole, so it has no total, as a percentage has none.
	ratio bool
	// calc is set for a calculated column.
	calc *tableCalculation
	// rollup is set for a column that comes from linked rows.
	rollup *tableRollup
	// stored is a calculated column that holds the value typed into it.
	stored bool
	// inSQL is a column whose stored values the database totals where they
	// are plain numbers; only its other values are read here, row by row.
	inSQL bool
	// settled is a column whose total no row read here changes.
	settled bool
	// digits is a lookup whose rows count only where its stored value has a
	// digit: the linked values the user may see are among those stored.
	digits bool
	// live is a rollup worked out from rows the viewer's row rules limit, so
	// what is stored tells nothing of its value.
	live bool
	// storedRollup is a rollup the viewer reads as its rows store it.
	storedRollup bool
	sum          float64
	min, max     float64
	count        int
	holdsDates   bool
	holdsText    bool
	unsupported  bool
}

func (c *footerColumn) add(n float64) {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return
	}

	if c.count == 0 || n < c.min {
		c.min = n
	}

	if c.count == 0 || n > c.max {
		c.max = n
	}

	c.sum += n
	c.count++
}

// total is what the footer shows: "" for none.
func (c *footerColumn) total() any {
	if c.count == 0 || c.ratio || c.holdsDates || c.holdsText {
		return ""
	}

	var v float64
	switch c.fn {
	case "AVERAGE":
		v = c.sum / float64(c.count)
	case "MIN":
		v = c.min
	case "MAX":
		v = c.max
	default:
		v = c.sum
	}

	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}

	return v
}

// GetFilteredTableFooter works the totals of a grid's calculated
// columns out over every row its filter shows and the subtasks beneath them,
// not the page. A column the server cannot work out is left out, and the
// grid totals it over its page as before.
func (a *App) GetFilteredTableFooter(ctx context.Context, workspaceID, tableID, viewID string, filters model.FilterPayload, user model.User) (map[string]any, *model.AppError) {
	q, appErr := a.prepareGridQuery(ctx, workspaceID, tableID, viewID, filters, user)
	if appErr != nil {
		return nil, appErr
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	viewerCtx := a.withRollupViewer(dbCtx, user, workspaceID)
	engine := a.tableCalculationsOf(viewerCtx, tableID)
	cols, _, _ := footerColumns(q, engine)
	if len(cols) == 0 {
		return map[string]any{}, nil
	}

	viewer, _ := viewerCtx.Value(rollupViewerKey{}).(*rollupViewer)
	for _, c := range cols {
		c.live = c.rollup != nil && a.limitsRollup(viewerCtx, viewer, *c.rollup)
		c.storedRollup = c.rollup != nil && !c.rollup.isLookup() && a.readsStoredRollup(viewerCtx, viewer, tableID, *c.rollup)
	}

	totals, err := a.keptFooterOf(viewerCtx, tableID, q, engine, func() (map[string]any, error) {
		return a.footerTotalsOf(dbCtx, q, cols, engine)
	})
	if err != nil {
		if !clientLeft(ctx) {
			tlog.Errorw("Failed to total a grid's columns", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		}

		return nil, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	return totals, nil
}

// keptFooterOf is the footer kept from an earlier request that read the same
// rows, fields and rollups as the viewer under ctx, or one worked out by work.
// A footer whose calculations read the clock as it is read changes without a
// write, so it is always worked out.
func (a *App) keptFooterOf(ctx context.Context, tableID string, q *gridQuery, engine *tableCalculations, work func() (map[string]any, error)) (map[string]any, error) {
	if engine != nil && slices.ContainsFunc(engine.calcs, func(f tableCalculation) bool { return f.readsTheClock() && !engine.kept[f.name] }) {
		return work()
	}

	viewer, _ := ctx.Value(rollupViewerKey{}).(*rollupViewer)
	tables := []string{tableID}
	var rollups []any
	if engine != nil {
		for _, r := range engine.rollups {
			tables = append(tables, r.spec.TableID)
			rollups = append(rollups, viewer.sees(r.spec), a.rollupScope(viewer, r.spec.TableID))
			for _, read := range a.rollupSourceTables(ctx, r) {
				tables = append(tables, read)
				rollups = append(rollups, a.rollupScope(viewer, read))
			}
		}
	}

	tables = append(tables, scopeParents(viewer, tables)...)

	hidden := slices.Sorted(maps.Keys(q.hidden))
	key, err := a.footers.key(tables, []any{q.headers, hidden, q.access, q.filter, rollups})
	if err != nil {
		return work()
	}

	return a.footers.get(ctx, key, work)
}

// scopeParents is every table whose rows decide which rows of tableIDs the
// viewer sees: the parents a lines table shows its lines through, and theirs.
func scopeParents(viewer *rollupViewer, tableIDs []string) []string {
	if viewer == nil || viewer.all {
		return nil
	}

	access := viewer.accessOf()
	seen := map[string]bool{}
	var parents []string
	next := slices.Clone(tableIDs)
	for len(next) > 0 {
		tableID := next[0]
		next = next[1:]

		for _, scope := range access.RowScopes(tableID) {
			if scope.LinesOf == "" || seen[scope.LinesOf] {
				continue
			}

			seen[scope.LinesOf] = true
			parents = append(parents, scope.LinesOf)
			next = append(next, scope.LinesOf)
		}
	}

	return parents
}

// footerTotalsOf totals in the database the columns whose values are stored,
// and reads here only the rows that are left: every row for a column the
// server works out as the grid shows it, and for a stored one, the rows whose
// value is not a plain number.
func (a *App) footerTotalsOf(ctx context.Context, q *gridQuery, cols []*footerColumn, engine *tableCalculations) (map[string]any, error) {
	inSQL := planFooterSQL(q, engine, cols)
	if len(inSQL) > 0 {
		names := make([]string, len(inSQL))
		for i, c := range inSQL {
			names[i] = c.name
		}

		stored, err := a.columnTotalsOf(ctx, q, inSQL, names)
		if err != nil {
			return nil, err
		}

		for i, c := range inSQL {
			c.addStored(stored[i])
		}
	}

	everyRow := false
	var odd model.OddRows
	for _, c := range cols {
		switch {
		case c.unsupported || c.settled:
		case c.inSQL:
			odd.Other = append(odd.Other, c.name)
		case c.digits:
			odd.Digits = append(odd.Digits, c.name)
		default:
			everyRow = true
		}
	}

	if !everyRow && len(odd.Other)+len(odd.Digits) == 0 {
		return footerTotals(func(func(map[string]any) error) error { return nil }, cols, engine, nil)
	}

	if everyRow {
		odd = model.OddRows{}
	}

	columns, dates := footerReads(q, engine, cols)

	// A footer whose columns read nothing, such as a calculation without a
	// formula, still walks the rows, and a query must select something.
	if len(columns) == 0 {
		columns = []string{"id"}
	}

	stream := func(fn func(map[string]any) error) error {
		return a.Store.Workspace.StreamBranchRows(ctx, q.tableName, q.access, q.filter, columns, odd, fn)
	}

	return footerTotals(stream, cols, engine, dates)
}

// columnTotalsOf totals the stored values of the columns in the database:
// from the table's kept totals where they serve the grid's rows, else over
// its rows.
func (a *App) columnTotalsOf(ctx context.Context, q *gridQuery, cols []*footerColumn, names []string) ([]model.ColumnTotals, error) {
	if q.access.SQL == "" && q.onlyStatus && !slices.ContainsFunc(cols, func(c *footerColumn) bool { return c.rollup != nil && !c.storedRollup }) {
		extremes := make([]bool, len(cols))
		for i, c := range cols {
			extremes[i] = c.fn == "MIN" || c.fn == "MAX"
		}

		kept, ok, err := a.Store.Workspace.KeptColumnTotals(ctx, q.tableName, q.byStatus, names, extremes)
		if err != nil {
			tlog.Warnw("Failed to read a table's kept totals; totalling its rows", "table", q.tableName, "error", err)
		}

		if ok {
			return kept, nil
		}
	}

	return a.Store.Workspace.TotalBranchColumns(ctx, q.tableName, q.access, q.filter, names)
}

// planFooterSQL marks the columns the database totals and settles those
// whose total is known without reading a row. It lists the columns whose
// stored values TotalBranchColumns is to read: a lookup among them is read
// only to learn which rows hold a digit, as the others hold no number.
func planFooterSQL(q *gridQuery, engine *tableCalculations, cols []*footerColumn) []*footerColumn {
	if engine == nil {
		return nil
	}

	stored := engine.rowFormulas()
	var read []*footerColumn
	for _, c := range cols {
		if c.unsupported || !q.isColumn(c.name) || q.hidden[c.name] {
			continue
		}

		switch {
		case c.storedRollup:
			c.inSQL = true
			read = append(read, c)
		case c.rollup != nil:
			if c.rollup.isLookup() && !c.live {
				read = append(read, c)
			}
		case c.stored:
			c.inSQL = true
			read = append(read, c)
		case c.calc.spec.Type == "expression" && returnsText(c.calc.ast):
			c.holdsText = true
			c.settled = true
		case !slices.Contains(stored, c.name) || !readsOnlyItsRow(q, engine, c.name):
		case c.calc.spec.Type == "expression":
			c.inSQL = true
			read = append(read, c)
		case dateFunctions[strings.ToUpper(c.calc.spec.Name)]:
		case !worksOut(c.calc.spec):
		case c.ratio || c.holdsText:
			c.settled = true
		default:
			c.inSQL = true
			read = append(read, c)
		}
	}

	return read
}

// readsOnlyItsRow is whether a stored calculation is worked out as the grid
// shows it to this user from its row's own plain fields alone: not from a
// date, or a rollup or lookup, which the user's access to the linked rows
// changes.
func readsOnlyItsRow(q *gridQuery, engine *tableCalculations, name string) bool {
	for read := range readsOf(q, engine, name) {
		if engine.rollupOf(read) != nil || slices.ContainsFunc(q.headers, func(h model.WorkspaceHeaders) bool {
			return h.Name == read && (h.HeaderType == "DATE" || h.HeaderUsage == "date")
		}) {
			return false
		}
	}

	return true
}

// readsOf names the fields a calculation reads, directly or through the
// calculations it reads, among the grid's columns and those the user may
// not see.
func readsOf(q *gridQuery, engine *tableCalculations, name string) map[string]bool {
	names := slices.Collect(maps.Keys(q.hidden))
	for _, h := range q.headers {
		names = append(names, h.Name)
	}

	reads := map[string]bool{}
	var visit func(calc string)
	visit = func(calc string) {
		i := slices.IndexFunc(engine.calcs, func(f tableCalculation) bool { return f.name == calc })
		if i < 0 {
			return
		}

		for _, n := range names {
			if !reads[n] && referencesField(engine.calcs[i].spec, n) {
				reads[n] = true
				visit(n)
			}
		}
	}

	visit(name)

	return reads
}

// worksOut is whether the server works a function out at all, which does not
// depend on the row.
func worksOut(spec appFormula) bool {
	_, ok := appCalculationOf(spec, nil, map[string]any{})

	return ok
}

// addStored adds what the database totalled of the column's stored values.
func (c *footerColumn) addStored(t model.ColumnTotals) {
	if c.rollup != nil && !c.storedRollup {
		c.settled = t.Digits == 0
		c.digits = !c.settled

		return
	}

	c.settled = t.Other == 0
	if t.Count == 0 {
		return
	}

	sum, _ := strconv.ParseFloat(t.Sum, 64)
	low, _ := strconv.ParseFloat(t.Min, 64)
	high, _ := strconv.ParseFloat(t.Max, 64)
	if c.count == 0 || low < c.min {
		c.min = low
	}

	if c.count == 0 || high > c.max {
		c.max = high
	}

	c.sum += sum
	c.count += t.Count
}

var plainNumber = regexp.MustCompile(model.PlainNumberPattern)

// totalledInSQL is whether the database has totalled a stored value: it is
// blank or a plain number.
func totalledInSQL(v any) bool {
	text, ok := v.(string)

	return v == nil || ok && (text == "" || plainNumber.MatchString(text))
}

// footerRollupRows is how many rows are read before their rollups are worked
// out together.
const footerRollupRows = 1000

// footerTotals reads the rows stream gives once and totals each column.
func footerTotals(stream func(func(map[string]any) error) error, cols []*footerColumn, engine *tableCalculations, dates []string) (map[string]any, error) {
	total := func(row map[string]any) {
		var text map[string]string
		var results map[string]any
		var filled map[string]any
		filledWorked := false
		datesFilled := func() map[string]any {
			if !filledWorked {
				filled = engine.runWithDatesFilled(row, dates)
				filledWorked = true
			}

			return filled
		}

		for _, c := range cols {
			if c.unsupported || c.settled || c.inSQL && totalledInSQL(row[c.name]) {
				continue
			}

			if c.rollup != nil {
				if n, ok := rollupNumber(row[c.name]); ok {
					c.add(n)
				}

				continue
			}

			if c.calc == nil || c.stored {
				c.add(footerNumber(row[c.name]))
				continue
			}

			if text == nil {
				text, results = engine.run(row, engine.input(row))
			}

			c.addCalculated(text, results, datesFilled)
		}
	}

	var batch []map[string]any
	flush := func() error {
		if err := engine.fillRollups(batch); err != nil {
			return err
		}

		for _, row := range batch {
			total(row)
		}

		batch = batch[:0]

		return nil
	}

	err := stream(func(row map[string]any) error {
		if engine == nil || len(engine.rollups) == 0 {
			total(row)
			return nil
		}

		if batch = append(batch, row); len(batch) == footerRollupRows {
			return flush()
		}

		return nil
	})
	if err == nil && len(batch) > 0 {
		err = flush()
	}

	if err != nil {
		return nil, err
	}

	totals := make(map[string]any, len(cols))
	for _, c := range cols {
		if !c.unsupported {
			totals[c.name] = c.total()
		}
	}

	return totals, nil
}

func (c *footerColumn) addCalculated(text map[string]string, results map[string]any, datesFilled func() map[string]any) {
	value, ok := text[c.name]
	if c.calc.spec.Type == "expression" {
		if !ok {
			return
		}

		result := results[c.name]
		if _, isDate := result.(time.Time); isDate {
			c.holdsDates = true
		}

		c.checkFilledDates(datesFilled)

		if returnsText(c.calc.ast) {
			c.holdsText = true
			return
		}

		if n, isNumber := result.(float64); isNumber {
			c.add(roundedTo2(n))
			return
		}

		n := readExprNumber(value)
		if math.IsNaN(n) && strings.TrimSpace(value) != "" && !strings.HasPrefix(value, "#") {
			c.holdsText = true
			return
		}

		c.add(n)

		return
	}

	if !ok {
		c.unsupported = true
		return
	}

	if _, isDate := results[c.name].(time.Time); isDate {
		return
	}

	n, isNumber := formulaNumber(value)
	if isNumber {
		c.add(roundedTo2(n))
	}
}

// checkFilledDates decides whether the column holds dates with every date
// field filled in, so that a column whose rows all have an empty date is
// still known to hold dates, which are not added up.
func (c *footerColumn) checkFilledDates(datesFilled func() map[string]any) {
	if c.holdsDates {
		return
	}

	results := datesFilled()
	if _, isDate := results[c.name].(time.Time); isDate {
		c.holdsDates = true
	}
}

// runWithDatesFilled works a row out with its empty date fields filled in. It
// gives nil when no date is empty.
func (c *tableCalculations) runWithDatesFilled(row map[string]any, dates []string) map[string]any {
	filled := false
	copied := make(map[string]any, len(row))
	for k, v := range row {
		copied[k] = v
	}

	for _, d := range dates {
		if v, has := copied[d]; !has || v == nil || fmt.Sprint(v) == "" {
			copied[d] = "2000-01-01"
			filled = true
		}
	}

	if !filled {
		return nil
	}

	_, results := c.run(copied, c.input(copied))

	return results
}

// footerColumns picks the columns that get a footer and the table columns
// their rows are read with.
func footerColumns(q *gridQuery, engine *tableCalculations) (cols []*footerColumn, columns []string, dates []string) {
	for _, h := range q.headers {
		switch h.HeaderUsage {
		case "calculations":
			c := &footerColumn{name: h.Name, fn: "SUM"}
			cols = append(cols, c)
			if r := engine.rollupOf(h.Name); r != nil {
				c.rollup = r
				c.fn = map[string]string{"AVERAGE": "AVERAGE", "MIN": "MIN", "MAX": "MAX"}[r.spec.Op]
				if c.fn == "" {
					c.fn = "SUM"
				}

				continue
			}

			if engine == nil || !engine.has(h.Name) {
				c.unsupported = true
				continue
			}

			i := slices.IndexFunc(engine.calcs, func(f tableCalculation) bool { return f.name == h.Name })
			c.calc = &engine.calcs[i]
			if c.calc.spec.Type == "expression" {
				continue
			}

			name := strings.ToUpper(c.calc.spec.Name)
			c.ratio = name == "DIVIDE"
			c.holdsText = slices.Contains(textFunctions, name)
			if slices.Contains([]string{"SUM", "AVERAGE", "MIN", "MAX", "PRODUCT"}, name) {
				c.fn = name
				if name == "PRODUCT" {
					c.fn = "SUM"
				}

				c.stored = !readsFormulaFields(c.calc.spec)
			}
		}
	}

	columns, dates = footerReads(q, engine, cols)

	return cols, columns, dates
}

// footerReads lists the table columns that the rows of the footer's columns
// still worked out here are read with, and the dates among them.
func footerReads(q *gridQuery, engine *tableCalculations, cols []*footerColumn) (columns []string, dates []string) {
	wanted := map[string]bool{}
	want := func(name string) {
		if q.isColumn(name) && !wanted[name] {
			wanted[name] = true
			columns = append(columns, name)
		}
	}

	for _, c := range cols {
		if c.unsupported || c.settled {
			continue
		}

		if c.rollup != nil {
			want("id")
			if c.storedRollup {
				want(c.name)
			}

			continue
		}

		want(c.name)
		if c.stored {
			continue
		}

		for _, read := range slices.Sorted(maps.Keys(readsOf(q, engine, c.name))) {
			want(read)
			if engine.rollupOf(read) != nil {
				want("id")
			}
		}
	}

	for _, h := range q.headers {
		if (h.HeaderType == "DATE" || h.HeaderUsage == "date") && wanted[h.Name] {
			dates = append(dates, h.Name)
		}
	}

	return columns, dates
}

// readsFormulaFields is whether a function formula reads any field; a field
// slot left empty reads none.
func readsFormulaFields(spec appFormula) bool {
	return slices.ContainsFunc(spec.Args, func(a model.FormulaArg) bool {
		return a.Type == "field" && strings.TrimSpace(stripFormulaQuotes(a.Value)) != ""
	})
}

// referencesField is whether a calculation may read the field: an Advanced
// one by a name that appears in its source, a function by an argument.
func referencesField(spec appFormula, name string) bool {
	if spec.Type == "expression" {
		return strings.Contains(spec.Source, name)
	}

	return slices.ContainsFunc(spec.Args, func(a model.FormulaArg) bool {
		return a.Type == "field" && stripFormulaQuotes(a.Value) == name
	})
}

// footerNumber reads a stored value as the grid does, toNumber in formulas.js.
func footerNumber(v any) float64 {
	switch val := v.(type) {
	case nil:
		return math.NaN()
	case float64:
		return val
	case int64:
		return float64(val)
	}

	n, ok := formulaNumber(fmt.Sprint(v))
	if !ok {
		return math.NaN()
	}

	return n
}

// roundedTo2 is a number as a cell shows it, roundDecimals(n, 2) in
// formulas.js.
func roundedTo2(n float64) float64 {
	if r, ok := exprRoundTo(n, 2, "").(float64); ok {
		return r
	}

	return n
}

var textFunctions = []string{
	"JOIN", "CONCAT", "CONCATENATE", "TEXTJOIN", "LEFT", "RIGHT", "MID", "TRIM", "UPPER", "LOWER",
	"PROPER", "REPLACE", "SUBSTITUTE", "REPT", "T", "TEXT", "DATETIME_FORMAT",
}

// returnsText is whether an expression's result is text, from its top-level
// function: a text function, a quoted string, or a choice with a text branch.
func returnsText(n *exprNode) bool {
	if n == nil {
		return false
	}

	switch n.kind {
	case "literal":
		text, isText := n.value.(string)

		return isText && text != ""
	case "call":
		if slices.Contains(textFunctions, n.name) {
			return true
		}

		switch n.name {
		case "IF":
			return len(n.args) > 2 && (returnsText(n.args[1]) || returnsText(n.args[2]))
		case "IFERROR", "IFS", "SWITCH":
			return slices.ContainsFunc(n.args, returnsText)
		}
	case "binary":
		return n.op == "&"
	}

	return false
}

// expressionReturnsText is whether an Advanced formula's source gives text.
func expressionReturnsText(source string) bool {
	ast, ok := parseAppExpression(source)

	return ok && returnsText(ast)
}
