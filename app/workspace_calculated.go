// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"maps"
	"slices"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// tableCalculations are a table's calculated fields, ready to be worked out
// for any number of its rows with the engine an app's submission uses.
type tableCalculations struct {
	meta    *model.TableHeaderMeta
	calcs   []tableCalculation
	options func(linkedID, id string) (string, bool)
	fields  []model.WorkspaceAppSectionField
	named   map[string]bool
}

type tableCalculation struct {
	name string
	spec appFormula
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
	for _, name := range slices.Sorted(maps.Keys(meta.Fields)) {
		f := meta.Fields[name]
		if f.FieldType != "calculations" || f.Formula == nil || model.IsServerKeptColumn(name) {
			continue
		}

		if spec, ok := parseAppFormula(f.Formula); ok {
			calcs = append(calcs, tableCalculation{name: name, spec: spec})
		}
	}

	if len(calcs) == 0 {
		return nil
	}

	return &tableCalculations{meta: meta, calcs: calcs, options: a.appOptionNames(ctx)}
}

func (c *tableCalculations) has(name string) bool {
	return slices.ContainsFunc(c.calcs, func(f tableCalculation) bool { return f.name == name })
}

// fieldsFor lists the columns of row as the calculations may name them. Rows
// read from one table share their columns, so the list is kept between them.
func (c *tableCalculations) fieldsFor(row map[string]any) []model.WorkspaceAppSectionField {
	same := len(row) == len(c.named)
	for name := range row {
		if !same {
			break
		}

		same = c.named[name]
	}

	if same {
		return c.fields
	}

	c.fields = make([]model.WorkspaceAppSectionField, 0, len(row))
	c.named = make(map[string]bool, len(row))
	for name := range row {
		f := c.meta.Fields[name]
		c.fields = append(c.fields, model.WorkspaceAppSectionField{HeaderName: name, FieldType: f.FieldType, Formula: f.Formula})
		c.named[name] = true
	}

	return c.fields
}

// input is a row's values as a calculation reads an app's answers.
func (c *tableCalculations) input(row map[string]any) map[string]any {
	input := make(map[string]any, len(row))
	for name, v := range row {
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
// each as text and an Advanced calculation's result as it is, so that a date
// can be told from text.
func (c *tableCalculations) run(row map[string]any, input map[string]any) (map[string]string, map[string]any) {
	text := map[string]string{}
	results := map[string]any{}
	fields := c.fieldsFor(row)
	for range 2 {
		for _, f := range c.calcs {
			if f.spec.Type == "expression" {
				result, ok := appExpressionValue(f.spec.Source, fields, input)
				if !ok {
					continue
				}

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
