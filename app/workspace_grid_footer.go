// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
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
	stored      bool
	sum         float64
	min, max    float64
	count       int
	holdsDates  bool
	holdsText   bool
	unsupported bool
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

	engine := a.tableCalculationsOf(a.withRollupViewer(dbCtx, user, workspaceID), tableID)
	cols, columns, dates := footerColumns(q, engine)
	if len(cols) == 0 {
		return map[string]any{}, nil
	}

	// A footer whose columns read nothing, such as a calculation without a
	// formula, still walks the rows, and a query must select something.
	if len(columns) == 0 {
		columns = []string{"id"}
	}

	stream := func(fn func(map[string]any) error) error {
		return a.Store.Workspace.StreamBranchRows(dbCtx, q.tableName, q.access, q.filter, columns, fn)
	}

	totals, err := footerTotals(stream, cols, engine, dates)
	if err != nil {
		if !clientLeft(ctx) {
			tlog.Errorw("Failed to total a grid's columns", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		}

		return nil, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	return totals, nil
}

// footerRollupRows is how many rows are read before their rollups are worked
// out together.
const footerRollupRows = 1000

// footerTotals reads the rows stream gives once and totals each column.
func footerTotals(stream func(func(map[string]any) error) error, cols []*footerColumn, engine *tableCalculations, dates []string) (map[string]any, error) {
	total := func(row map[string]any) {
		var text map[string]string
		var results map[string]any
		for _, c := range cols {
			if c.unsupported {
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

			c.addCalculated(engine, row, text, results, dates)
		}
	}

	var batch []map[string]any
	flush := func() {
		engine.fillRollups(batch)
		for _, row := range batch {
			total(row)
		}

		batch = batch[:0]
	}

	err := stream(func(row map[string]any) error {
		if engine == nil || len(engine.rollups) == 0 {
			total(row)
			return nil
		}

		if batch = append(batch, row); len(batch) == footerRollupRows {
			flush()
		}

		return nil
	})
	if err == nil && len(batch) > 0 {
		flush()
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

func (c *footerColumn) addCalculated(engine *tableCalculations, row map[string]any, text map[string]string, results map[string]any, dates []string) {
	value, ok := text[c.name]
	if c.calc.spec.Type == "expression" {
		if !ok {
			return
		}

		result := results[c.name]
		if _, isDate := result.(time.Time); isDate {
			c.holdsDates = true
		}

		c.checkFilledDates(engine, row, dates)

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
func (c *footerColumn) checkFilledDates(engine *tableCalculations, row map[string]any, dates []string) {
	if c.holdsDates {
		return
	}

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
		return
	}

	_, results := engine.run(copied, engine.input(copied))
	if _, isDate := results[c.name].(time.Time); isDate {
		c.holdsDates = true
	}
}

// footerColumns picks the columns that get a footer and the table columns
// their rows are read with.
func footerColumns(q *gridQuery, engine *tableCalculations) (cols []*footerColumn, columns []string, dates []string) {
	wanted := map[string]bool{}
	want := func(name string) {
		if q.isColumn(name) && !q.hidden[name] && !wanted[name] {
			wanted[name] = true
			columns = append(columns, name)
		}
	}

	for _, h := range q.headers {
		if h.HeaderType == "DATE" || h.HeaderUsage == "date" {
			dates = append(dates, h.Name)
		}
	}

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

				want("id")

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

			if c.stored {
				want(h.Name)
			}
		}
	}

	if engine != nil {
		for _, f := range engine.calcs {
			for _, h := range q.headers {
				if referencesField(f.spec, h.Name) {
					want(h.Name)
				}
			}

			want(f.name)
		}
	}

	var usedDates []string
	for _, d := range dates {
		if wanted[d] {
			usedDates = append(usedDates, d)
		}
	}

	for _, c := range cols {
		if c.calc == nil && c.rollup == nil && !wanted[c.name] {
			c.unsupported = true
		}
	}

	return cols, columns, usedDates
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
