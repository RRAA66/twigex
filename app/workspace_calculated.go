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
	fillRollups func(rows []map[string]any) error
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
	// clockStored is whether the table stores its calculations that read the
	// clock, model.ClockStored; kept names them, and a read shows what is
	// stored rather than working them out.
	clockStored bool
	kept        map[string]bool
}

type tableCalculation struct {
	name string
	spec appFormula
	ast  *exprNode
}

// tableCalculationsOf reads a table's calculated fields; it is nil when the
// table has none the server works out.
func (a *App) tableCalculationsOf(ctx context.Context, tableID string) *tableCalculations {
	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to read a table's fields to work out its calculations", "table_id", tableID, "error", err)
		return nil
	}

	return a.calculationsFrom(ctx, tableID, meta)
}

// calculationsFrom is tableCalculationsOf from fields already read.
func (a *App) calculationsFrom(ctx context.Context, tableID string, meta *model.TableHeaderMeta) *tableCalculations {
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
	c.fillRollups = func(rows []map[string]any) error { return a.readRollups(ctx, tableID, rollups, rows) }
	c.options = func(linkedID, id string) (string, bool) {
		optionsMu.Lock()
		defer optionsMu.Unlock()

		return options(linkedID, id)
	}

	readable := slices.AppendSeq(model.SystemFieldNames(), maps.Keys(meta.Fields))
	for _, f := range calcs {
		for _, name := range readable {
			if name == f.name || !referencesField(f.spec, name) {
				continue
			}

			c.read[name] = true
			c.chained = c.chained || c.has(name)
		}
	}

	if slices.ContainsFunc(calcs, tableCalculation.readsTheClock) && a.clockMode(ctx, tableID) == model.ClockStored {
		c.clockStored = true
		c.kept = map[string]bool{}
		for _, name := range c.clockReaders() {
			c.kept[name] = true
		}
	}

	return c
}

// clockReaders names the calculations that a table stores only when it
// stores those that read the clock: these and the ones that read them.
func (c *tableCalculations) clockReaders() []string {
	read := c.storedFormulas(false)

	return slices.DeleteFunc(c.storedFormulas(true), func(name string) bool { return slices.Contains(read, name) })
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

// rollupsRead lists the rollups and lookups a field is, or reads directly or
// through other calculations.
func (c *tableCalculations) rollupsRead(name string) []tableRollup {
	if r := c.rollupOf(name); r != nil {
		return []tableRollup{*r}
	}

	var read []tableRollup
	seen := map[string]bool{}
	var visit func(calc string)
	visit = func(calc string) {
		i := slices.IndexFunc(c.calcs, func(f tableCalculation) bool { return f.name == calc })
		if i < 0 || seen[calc] {
			return
		}

		seen[calc] = true
		for _, r := range c.rollups {
			if !seen[r.name] && referencesField(c.calcs[i].spec, r.name) {
				seen[r.name] = true
				read = append(read, r)
			}
		}

		for _, f := range c.calcs {
			if referencesField(c.calcs[i].spec, f.name) {
				visit(f.name)
			}
		}
	}

	visit(name)

	return read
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

// rowFormulas names the rollups, the lookups and the calculations that read
// nothing but their own row, its links, lookups and rollups: no TODAY() or
// NOW(), and no calculation that does. A save may store them, as they change
// only with the row or the rows it links to, whose saves store them again.
func (c *tableCalculations) rowFormulas() []string {
	return c.storedFormulas(c.clockStored)
}

// storedFormulas is rowFormulas with the calculations that read the clock
// among them when clockStored is set.
func (c *tableCalculations) storedFormulas(clockStored bool) []string {
	outside := map[string]bool{}
	for _, f := range c.calcs {
		if f.readsTheClock() && !clockStored {
			outside[f.name] = true
		}
	}

	for grew := true; grew; {
		grew = false
		for _, f := range c.calcs {
			if outside[f.name] {
				continue
			}

			for name := range outside {
				if referencesField(f.spec, name) {
					outside[f.name] = true
					grew = true

					break
				}
			}
		}
	}

	var names []string
	for _, r := range c.rollups {
		names = append(names, r.name)
	}

	for _, f := range c.calcs {
		if !outside[f.name] {
			names = append(names, f.name)
		}
	}

	return names
}

func (r tableRollup) isLookup() bool {
	return r.spec.Op == "LOOKUP"
}

func (c *tableCalculations) lookups() []tableRollup {
	var lookups []tableRollup
	for _, r := range c.rollups {
		if r.isLookup() {
			lookups = append(lookups, r)
		}
	}

	return lookups
}

func (f tableCalculation) readsTheClock() bool {
	if f.spec.Type != "expression" {
		return clockFunctions[strings.ToUpper(f.spec.Name)]
	}

	var reads func(n *exprNode) bool
	reads = func(n *exprNode) bool {
		if n == nil {
			return false
		}

		if n.kind == "call" && clockFunctions[n.name] {
			return true
		}

		return reads(n.left) || reads(n.right) || slices.ContainsFunc(n.args, reads)
	}

	return reads(f.ast)
}

var clockFunctions = map[string]bool{"TODAY": true, "NOW": true}

// rowFormulasOf is rowFormulas of a table, kept until one of its fields
// changes (forgetRowFormulas).
func (a *App) rowFormulasOf(ctx context.Context, tableID string) []string {
	if names, ok := a.rowFormulas.Load(tableID); ok {
		return names.([]string)
	}

	generation := a.rowFormulasGeneration.Load()
	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to read a table's fields to find its row formulas", "table_id", tableID, "error", err)
		return nil
	}

	var names []string
	if engine := a.calculationsFrom(ctx, tableID, meta); engine != nil {
		names = engine.rowFormulas()
	}

	// Fields read before a change was forgotten would be kept after it.
	if a.rowFormulasGeneration.Load() == generation {
		a.rowFormulas.Store(tableID, names)
	}

	return names
}

// storeOptionReadersAgain stores again the row formulas that read the field
// whose options optionTableID holds, after an option was renamed or deleted
// around the save that stores them.
func (a *App) storeOptionReadersAgain(ctx context.Context, workspaceID, optionTableID string) {
	tableID, field, err := a.optionTableField(ctx, optionTableID)
	if err != nil {
		tlog.Errorw("Failed to find the field of an option table", "table_id", optionTableID, "error", err)
		return
	}

	a.storeRollupsReading(ctx, workspaceID, tableID, field)
	stored := a.rowFormulasOf(ctx, tableID)
	if len(stored) == 0 {
		return
	}

	engine := a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return
	}

	var fields []string
	for _, name := range engine.readers(field) {
		if slices.Contains(stored, name) {
			fields = append(fields, name)
		}
	}

	a.refreshStoredValues(ctx, workspaceID, tableID, fields)
}

// storeRollupsReading stores again, in each table whose rollups read the
// field of tableID, those rollups and what reads them, after the field was
// written without a save, as an option's deletion clears it.
func (a *App) storeRollupsReading(ctx context.Context, workspaceID, tableID, field string) {
	holders, err := a.Store.Workspace.GetRollupTables(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to find the tables whose rollups read a table", "table_id", tableID, "error", err)
		return
	}

	for _, holder := range holders {
		engine := a.tableCalculationsOf(ctx, holder)
		if engine == nil {
			continue
		}

		stored := a.rowFormulasOf(ctx, holder)
		var fields []string
		for _, r := range engine.rollups {
			if r.isLookup() || r.spec.TableID != tableID || r.spec.SourceField != field {
				continue
			}

			for _, name := range engine.readers(r.name) {
				if slices.Contains(stored, name) && !slices.Contains(fields, name) {
					fields = append(fields, name)
				}
			}
		}

		a.refreshStoredValues(ctx, workspaceID, holder, fields)
	}
}

func (a *App) forgetRowFormulas(tableIDs ...string) {
	a.rowFormulasGeneration.Add(1)
	for _, id := range tableIDs {
		a.rowFormulas.Delete(id)
	}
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
		if !c.kept[name] {
			row[name] = value
		}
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
		a.fillRollups(ctx, tableID, engine.rollups, rows)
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
