// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

func (a *App) checkFormDefaults(ctx context.Context, workspaceID, tableID string, fields []model.WorkspaceFormField, user model.User, failedID string) *model.AppError {
	invalid := model.NewAppError("request.invalid", http.StatusBadRequest)

	withDefault := slices.DeleteFunc(slices.Clone(fields), func(f model.WorkspaceFormField) bool {
		return f.DefaultValue == ""
	})
	if len(withDefault) == 0 {
		return nil
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to load the form's table fields", "table_id", tableID, "error", err)
		return model.NewAppError(failedID, http.StatusInternalServerError)
	}

	for i := range withDefault {
		if !meta.DescribeFormField(tableID, &withDefault[i]) {
			return invalid
		}
	}

	linkTables := map[string]bool{}
	if slices.ContainsFunc(withDefault, isMasterLinkField) {
		form := &model.WorkspaceFormWithFields{WorkspaceForm: model.WorkspaceForm{WorkspaceID: workspaceID, TableID: tableID}}

		tables, appErr := a.formLinkTables(ctx, user, form)
		if appErr != nil {
			return appErr
		}

		for _, t := range tables {
			linkTables[t.ID] = true
		}
	}

	scratch := model.FormTask{Values: map[string]any{}, Links: map[string][]string{}, Selects: map[string]string{}}
	for _, f := range withDefault {
		if f.FieldType == "file" || isCalculationField(f) || len(f.DefaultValue) > maxFormTextBytes {
			return invalid
		}

		if appErr := a.setFormValue(ctx, workspaceID, f, f.DefaultValue, linkTables, &scratch); appErr != nil {
			return appErr
		}
	}

	return nil
}

func (a *App) presetFormValues(ctx context.Context, form *model.WorkspaceFormWithFields, linkTables map[string]bool, task *model.FormTask) *model.AppError {
	for _, f := range form.Fields {
		if f.Visible || f.DefaultValue == "" || !presetsDefault(f) {
			continue
		}

		if appErr := a.setFormDefault(ctx, form.WorkspaceID, f, linkTables, task); appErr != nil {
			return appErr
		}
	}

	return nil
}

func presetsDefault(f model.WorkspaceFormField) bool {
	return f.FieldType != "file" && !isCalculationField(f) && !model.IsServerKeptColumn(f.HeaderName)
}

func (a *App) prepareBuilderForm(ctx context.Context, user model.User, form *model.WorkspaceFormWithFields) *model.AppError {
	a.nameFormDefaults(ctx, user, form.WorkspaceID, form.Fields)

	tables, appErr := a.formLinkTables(ctx, user, form)
	if appErr != nil {
		return appErr
	}
	form.LinkTables = tables

	return nil
}

// A default the submitter cannot see or change is left out once it no
// longer holds, such as a deleted option or row or a member who left, so
// the form keeps taking submissions until an editor saves it again.
func (a *App) setFormDefault(ctx context.Context, workspaceID string, f model.WorkspaceFormField, linkTables map[string]bool, task *model.FormTask) *model.AppError {
	appErr := a.setFormValue(ctx, workspaceID, f, f.DefaultValue, linkTables, task)
	if appErr != nil && appErr.Status == http.StatusBadRequest {
		tlog.Warnw("Left out a form default that no longer holds",
			"field", f.HeaderName,
			"error", appErr.ID,
		)
		return nil
	}

	if appErr != nil || len(task.Links[f.HeaderName]) == 0 {
		return appErr
	}

	return a.keepExistingDefaultLinks(ctx, f, task)
}

func (a *App) keepExistingDefaultLinks(ctx context.Context, f model.WorkspaceFormField, task *model.FormTask) *model.AppError {
	ids := task.Links[f.HeaderName]

	tableName, err := a.Store.Workspace.GetTableName(pickedTable(f))
	var rows []map[string]any
	if err == nil {
		rows, err = a.Store.Workspace.GetLinkedRecordsLite(ctx, tableName, "", ids, len(ids), 0, model.SQLFilter{})
	}

	if err != nil {
		tlog.Errorw("Failed to check a form default's linked rows",
			"field", f.HeaderName,
			"error", err,
		)
		return model.NewAppError("workspace.form_submit_failed", http.StatusInternalServerError)
	}

	found := make(map[string]bool, len(rows))
	for _, row := range rows {
		id, _ := row["id"].(string)
		found[id] = true
	}

	kept := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !found[id] })

	if len(kept) < len(ids) {
		tlog.Warnw("Left out a form default's deleted rows", "field", f.HeaderName)
	}

	if len(kept) == 0 {
		delete(task.Links, f.HeaderName)
		return nil
	}

	task.Links[f.HeaderName] = kept

	return nil
}

// Names come from the rows the user may see.
func (a *App) nameFormDefaults(ctx context.Context, user model.User, workspaceID string, fields []model.WorkspaceFormField) {
	for i, f := range fields {
		if f.DefaultValue == "" || f.LinkedID == "" {
			continue
		}

		tableID := pickedTable(f)

		access := model.SQLFilter{}
		if !f.SingleSelect {
			if !a.canReadTable(ctx, user, workspaceID, tableID) {
				continue
			}

			access = a.assignedOnlyFilter(user, workspaceID, tableID)
		}

		ids := strings.Split(f.DefaultValue, ",")

		tableName, err := a.Store.Workspace.GetTableName(tableID)
		var rows []map[string]any
		if err == nil {
			rows, err = a.Store.Workspace.GetLinkedRecordsLite(ctx, tableName, "", ids, len(ids), 0, access)
		}

		if err != nil {
			tlog.Warnw("Failed to name a form field's default", "table_id", tableID, "error", err)
			continue
		}

		byID := make(map[string]model.FormLinkedItem, len(rows))
		for _, row := range rows {
			id, _ := row["id"].(string)
			name, _ := row["name"].(string)
			color, _ := row["color"].(string)
			byID[id] = model.FormLinkedItem{ID: id, Name: name, Color: color}
		}

		for _, id := range ids {
			if item, ok := byID[id]; ok {
				fields[i].DefaultItems = append(fields[i].DefaultItems, item)
			}
		}
	}
}
