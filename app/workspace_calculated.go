// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// tableCalculations are a table's calculated fields, ready to be worked out
// for any number of its rows with the engine an app's submission uses.
type tableCalculations struct {
	meta  *model.TableHeaderMeta
	calcs []tableCalculation
	// rollups are the fields that come from linked rows; fillRollups gives
	// their values to a batch of rows.
	rollups     []tableRollup
	fillRollups func(rows []map[string]any)
	options     func(linkedID, id string) (string, bool)
	// mu guards fields and named, which a call replaces and never changes, so
	// that rows may be worked out at once.
	mu     sync.Mutex
	fields []model.WorkspaceAppSectionField
	named  map[string]bool
	// read are the fields a calculation reads; only they are made ready.
	read map[string]bool
	// chained is whether a calculation reads another, so they are worked out
	// twice.
	chained bool
}

type tableCalculation struct {
	name string
	spec appFormula
	ast  *exprNode
}

// tableCalculationsOf reads a table's calculated fields; it is nil when the
// table has none the server works out.
func (a *App) tableCalculationsOf(ctx context.Context, tableID string) *tableCalculations {
	meta, err := a.Store.Workspace.GetTableHeaderMeta(tableID)
	if err != nil {
		tlog.Errorw("Failed to read a table's fields to work out its calculations", "table_id", tableID, "error", err)
		return nil
	}

	var calcs []tableCalculation
	var rollups []tableRollup
	for _, name := range slices.Sorted(maps.Keys(meta.Fields)) {
		f := meta.Fields[name]
		if f.FieldType != "calculations" || f.Formula == nil || model.IsServerKeptColumn(name) {
			continue
		}

		if rollup, ok := f.Formula.Rollup(); ok {
			rollups = append(rollups, tableRollup{name: name, spec: rollup})
			continue
		}

		spec, ok := parseAppFormula(f.Formula)
		if !ok {
			continue
		}

		calc := tableCalculation{name: name, spec: spec}
		if spec.Type == "expression" {
			calc.ast, _ = parseAppExpression(spec.Source)
		}

		calcs = append(calcs, calc)
	}

	if len(calcs) == 0 && len(rollups) == 0 {
		return nil
	}

	calcs = inDependencyOrder(calcs)
	options := a.appOptionNames(ctx)
	var optionsMu sync.Mutex
	c := &tableCalculations{meta: meta, calcs: calcs, rollups: rollups, read: map[string]bool{}}
	c.fillRollups = func(rows []map[string]any) { a.fillRollups(ctx, tableID, rollups, rows) }
	c.options = func(linkedID, id string) (string, bool) {
		optionsMu.Lock()
		defer optionsMu.Unlock()

		return options(linkedID, id)
	}

	for _, f := range calcs {
		for name := range meta.Fields {
			if name == f.name || !referencesField(f.spec, name) {
				continue
			}

			c.read[name] = true
			c.chained = c.chained || c.has(name)
		}
	}

	return c
}

// inDependencyOrder puts each calculation after the ones it reads, in name
// order otherwise. Calculations that read each other in a circle keep their
// name order at the end, as run's second pass has always treated them.
func inDependencyOrder(calcs []tableCalculation) []tableCalculation {
	ordered := make([]tableCalculation, 0, len(calcs))
	placed := make([]bool, len(calcs))
	for len(ordered) < len(calcs) {
		next := -1
		for i, f := range calcs {
			if placed[i] {
				continue
			}

			ready := true
			for j, g := range calcs {
				if i != j && !placed[j] && referencesField(f.spec, g.name) {
					ready = false

					break
				}
			}

			if ready {
				next = i

				break
			}
		}

		if next < 0 {
			for i, f := range calcs {
				if !placed[i] {
					ordered = append(ordered, f)
				}
			}

			break
		}

		placed[next] = true
		ordered = append(ordered, calcs[next])
	}

	return ordered
}

func (c *tableCalculations) rollupOf(name string) *tableRollup {
	if c == nil {
		return nil
	}

	i := slices.IndexFunc(c.rollups, func(r tableRollup) bool { return r.name == name })
	if i < 0 {
		return nil
	}

	return &c.rollups[i]
}

// fromRollups lists the calculations that read a rollup, directly or through
// other calculations.
func (c *tableCalculations) fromRollups() []string {
	reads := map[string]bool{}
	for _, r := range c.rollups {
		reads[r.name] = true
	}

	var names []string
	for grew := true; grew; {
		grew = false
		for _, f := range c.calcs {
			if reads[f.name] {
				continue
			}

			for name := range reads {
				if referencesField(f.spec, name) {
					reads[f.name] = true
					names = append(names, f.name)
					grew = true

					break
				}
			}
		}
	}

	return names
}

func (c *tableCalculations) has(name string) bool {
	return slices.ContainsFunc(c.calcs, func(f tableCalculation) bool { return f.name == name })
}

// fieldsFor lists the columns of row as the calculations may name them. Rows
// read from one table share their columns, so the list is kept between them.
func (c *tableCalculations) fieldsFor(row map[string]any) ([]model.WorkspaceAppSectionField, map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	same := len(row) == len(c.named)
	for name := range row {
		if !same {
			break
		}

		same = c.named[name]
	}

	if same {
		return c.fields, c.named
	}

	c.fields = make([]model.WorkspaceAppSectionField, 0, len(row))
	c.named = make(map[string]bool, len(row))
	for name := range row {
		f := c.meta.Fields[name]
		c.fields = append(c.fields, model.WorkspaceAppSectionField{HeaderName: name, FieldType: f.FieldType, Formula: f.Formula})
		c.named[name] = true
	}

	return c.fields, c.named
}

// input is a row's values as a calculation reads an app's answers.
func (c *tableCalculations) input(row map[string]any) map[string]any {
	input := make(map[string]any, len(c.read))
	for name, v := range row {
		if !c.read[name] {
			continue
		}

		input[name] = calculationValue(v, c.meta.Fields[name].FieldType)

		linkedID := c.meta.Links[name]
		if id, ok := input[name].(string); ok && id != "" && c.meta.LinkedTables[linkedID].SingleSelect {
			if option, found := c.options(linkedID, id); found {
				input[name] = option
			}
		}
	}

	return input
}

// run works the calculations out from input, which it adds them to. It gives
// each as text and an Advanced calculation's or date function's result as it
// is, so that a date can be told from text.
func (c *tableCalculations) run(row map[string]any, input map[string]any) (map[string]string, map[string]any) {
	text := map[string]string{}
	results := map[string]any{}
	fields, named := c.fieldsFor(row)
	lookup := func(name string) (interface{}, bool) {
		value, answered := input[name]
		if answered && value == nil {
			return exprNull{}, named[name]
		}

		return value, named[name]
	}

	passes := 1
	if c.chained {
		passes = 2
	}

	for range passes {
		for _, f := range c.calcs {
			if f.spec.Type == "expression" {
				if f.ast == nil {
					continue
				}

				result, ok := evaluateParsedExpression(f.ast, lookup)
				if !ok {
					continue
				}

				value := exprResultText(result)
				input[f.name] = value
				text[f.name] = value
				results[f.name] = result

				continue
			}

			if dateFunctions[strings.ToUpper(f.spec.Name)] {
				result := dateFormulaValue(f.spec, input)
				value := exprResultText(result)
				input[f.name] = value
				text[f.name] = value
				results[f.name] = result

				continue
			}

			if value, ok := appCalculationOf(f.spec, fields, input); ok {
				input[f.name] = value
				text[f.name] = value
			}
		}
	}

	return text, results
}

// work gives the calculated fields the server works out for row, by name.
func (c *tableCalculations) work(row map[string]any) map[string]string {
	text, _ := c.run(row, c.input(row))

	return text
}

// fill puts the values work gives into row.
func (c *tableCalculations) fill(row map[string]any) {
	for name, value := range c.work(row) {
		row[name] = value
	}
}

// withCalculatedValues puts the values the server works out for a table's
// calculated fields into its rows, which are as the database holds them: a
// field it cannot work out keeps what is stored. Call it before the rows'
// links and options are filled in, as the calculations read them as stored.
func (a *App) withCalculatedValues(ctx context.Context, tableID string, headers []model.WorkspaceHeaders, rows []map[string]interface{}) {
	if len(rows) == 0 || !slices.ContainsFunc(headers, func(h model.WorkspaceHeaders) bool { return h.HeaderUsage == "calculations" }) {
		return
	}

	engine := a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return
	}

	if len(engine.rollups) > 0 {
		engine.fillRollups(rows)
	}

	if len(engine.calcs) == 0 {
		return
	}

	workers := min(runtime.GOMAXPROCS(0), 4, len(rows)/parallelRows)
	if workers < 2 {
		for _, row := range rows {
			engine.fill(row)
		}

		return
	}

	var wg sync.WaitGroup
	for w := range workers {
		part := rows[w*len(rows)/workers : (w+1)*len(rows)/workers]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, row := range part {
				engine.fill(row)
			}
		}()
	}

	wg.Wait()
}

// parallelRows is how many rows a worker is given at least: fewer are worked
// out one after another, as starting a worker costs more than they do.
const parallelRows = 200
