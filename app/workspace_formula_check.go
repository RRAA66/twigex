// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// checkExpressionFormula refuses an Advanced formula that does not parse,
// calls a function there is none of, or reads a field the table does not
// have, with what the formula editor says of it. Only a formula being saved
// is checked; stored ones are read as they are.
func (a *App) checkExpressionFormula(ctx context.Context, tableID string, formula *model.FormulaSpec) *model.AppError {
	if formula == nil || formula.Type != "expression" {
		return nil
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to check a formula", "table_id", tableID, "error", err)
		return model.NewAppError("workspace.field_formula_update_failed", http.StatusInternalServerError)
	}

	return expressionFormulaError(formula.Source, func(name string) bool {
		_, ok := meta.Fields[name]

		return ok || model.SystemFieldData(tableID, name) != nil
	})
}

func expressionFormulaError(source string, isField func(string) bool) *model.AppError {
	if len(source) > maxExpressionLength {
		return model.NewAppError("workspace.field_formula_invalid", http.StatusBadRequest)
	}

	tokens, err := tokenizeExpression(source)
	if err != nil {
		return model.NewAppError("workspace.field_formula_invalid", http.StatusBadRequest)
	}

	p := &exprParser{tokens: tokens}
	ast, err := p.parse()
	if err != nil {
		if p.peek().kind == "eof" {
			return model.NewAppError("workspace.field_formula_ends_too_early", http.StatusBadRequest)
		}

		return model.NewAppError("workspace.field_formula_invalid", http.StatusBadRequest)
	}

	return unknownNameInExpression(ast, isField)
}

func unknownNameInExpression(node *exprNode, isField func(string) bool) *model.AppError {
	if node == nil {
		return nil
	}

	switch node.kind {
	case "call":
		if _, ok := exprFunctions[node.name]; !ok {
			return model.NewAppErrorWithParams("workspace.field_formula_unknown_function", http.StatusBadRequest, map[string]any{"Name": node.name})
		}
	case "field":
		if !isField(exprTrim(node.name)) {
			return model.NewAppErrorWithParams("workspace.field_formula_unknown_field", http.StatusBadRequest, map[string]any{"Name": node.name})
		}
	}

	for _, child := range append([]*exprNode{node.left, node.right}, node.args...) {
		if appErr := unknownNameInExpression(child, isField); appErr != nil {
			return appErr
		}
	}

	return nil
}
