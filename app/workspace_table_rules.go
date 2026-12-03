// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// ruledTables answers whether a table keeps its own rules: it holds the
// lines of another table, or another table holds its lines.
func ruledTables(all []model.WorkspaceTableRules) func(tableID string) bool {
	ruled := map[string]bool{}
	for _, r := range all {
		if r.LinesOfTableID != "" {
			ruled[r.TableID] = true
			ruled[r.LinesOfTableID] = true
		}
	}

	return func(tableID string) bool { return ruled[tableID] }
}

// applyTableRules gives each section of a ruled table its table's totals,
// numbering and fetched values in place of the section's own, so the app
// page previews and the submit works out what the table says.
func applyTableRules(app *model.WorkspaceApp) {
	ruled := ruledTables(app.TableRules)
	own := map[string]model.WorkspaceTableRules{}
	for _, r := range app.TableRules {
		own[r.TableID] = r
	}

	for i := range app.Sections {
		s := &app.Sections[i]
		if !ruled(s.TableID) {
			continue
		}

		table := own[s.TableID]
		s.RulesFromTable = true
		s.LinesOfTableID, s.LinesLinkField = table.LinesOfTableID, table.LinesLinkField

		s.AutoNumberEnabled, s.AutoNumberField, s.AutoNumberPrefix, s.AutoNumberPadding = false, "", "", 0
		if n := table.Rules.AutoNumber; n != nil && n.Field != "" {
			s.AutoNumberEnabled, s.AutoNumberField, s.AutoNumberPrefix, s.AutoNumberPadding = true, n.Field, n.Prefix, n.Padding
		}

		s.AggregationRules = nil
		for _, t := range table.Rules.Totals {
			j := slices.IndexFunc(app.Sections, func(src model.WorkspaceAppSection) bool {
				return src.TableID == t.LinesTableID && src.SectionType == "repeating"
			})
			if s.SectionType == "form" && j >= 0 {
				s.AggregationRules = append(s.AggregationRules, model.AggregationRule{
					TargetField: t.TargetField, SourceSectionID: app.Sections[j].ID, SourceField: t.SourceField, Op: t.Op,
				})
			}
		}

		fetch := map[string]model.TableFetchRule{}
		for _, f := range table.Rules.FetchFrom {
			fetch[f.Field] = f
		}

		fields := slices.Clone(s.Fields)
		for j := range fields {
			r := fetch[fields[j].HeaderName]
			fields[j].FetchFromField, fields[j].FetchFromCol = r.LinkField, r.Col
		}

		s.Fields = fields
	}
}

// keepSectionRules leaves a section of a ruled table the rules it has
// stored: the builder was shown its table's, which are not the app's to
// save.
func keepSectionRules(sections []model.WorkspaceAppSection, current *model.WorkspaceApp) {
	ruled := ruledTables(current.TableRules)
	for i := range sections {
		s := &sections[i]
		j := slices.IndexFunc(current.Sections, func(c model.WorkspaceAppSection) bool { return c.ID == s.ID })
		if j < 0 || !ruled(current.Sections[j].TableID) {
			continue
		}

		stored := current.Sections[j]
		s.AggregationRules = stored.AggregationRules
		s.AutoNumberEnabled, s.AutoNumberField, s.AutoNumberPrefix, s.AutoNumberPadding =
			stored.AutoNumberEnabled, stored.AutoNumberField, stored.AutoNumberPrefix, stored.AutoNumberPadding

		fetch := map[string][2]string{}
		for _, f := range stored.Fields {
			fetch[f.HeaderName] = [2]string{f.FetchFromField, f.FetchFromCol}
		}

		for k := range s.Fields {
			r := fetch[s.Fields[k].HeaderName]
			s.Fields[k].FetchFromField, s.Fields[k].FetchFromCol = r[0], r[1]
		}
	}
}

func (a *App) checkTableRulesAccess(ctx context.Context, user model.User, workspaceID, tableID string) *model.AppError {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return a.CheckTableInWorkspace(ctx, workspaceID, tableID)
}

// GetTableRulesView reads what the table settings show.
func (a *App) GetTableRulesView(ctx context.Context, workspaceID, tableID string, user model.User) (*model.TableRulesView, *model.AppError) {
	if appErr := a.checkTableRulesAccess(ctx, user, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	return a.tableRulesView(ctx, workspaceID, tableID)
}

func (a *App) tableRulesView(ctx context.Context, workspaceID, tableID string) (*model.TableRulesView, *model.AppError) {
	all, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Errorw("Failed to read a table's rules", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	view := &model.TableRulesView{
		Rules:       model.WorkspaceTableRules{TableID: tableID, WorkspaceID: workspaceID},
		LinesTables: []model.WorkspaceTableRules{},
		LinkFields:  []model.TableLinkField{},
	}

	for _, r := range all {
		switch {
		case r.TableID == tableID:
			view.Rules = r
		case r.LinesOfTableID == tableID:
			view.LinesTables = append(view.LinesTables, r)
		}
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(tableID)
	if err != nil {
		tlog.Errorw("Failed to read a table's fields", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	for name, linkID := range meta.Links {
		linked := meta.LinkedTables[linkID]
		if linked.SingleSelect || linked.ParentTableID == "" {
			continue
		}

		display := meta.Fields[name].DisplayName
		view.LinkFields = append(view.LinkFields, model.TableLinkField{Name: name, DisplayName: cmp.Or(display, name), TargetTableID: linked.ParentTableID})
	}

	slices.SortFunc(view.LinkFields, func(x, y model.TableLinkField) int { return cmp.Compare(x.DisplayName, y.DisplayName) })

	return view, nil
}

// SaveTableRules sets the totals, numbering and fetched values of a table
// that holds lines or whose lines another table holds.
func (a *App) SaveTableRules(ctx context.Context, workspaceID, tableID string, rules model.TableRules, user model.User) (*model.TableRulesView, *model.AppError) {
	if appErr := a.checkTableRulesAccess(ctx, user, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	view, appErr := a.tableRulesView(ctx, workspaceID, tableID)
	if appErr != nil {
		return nil, appErr
	}

	if view.Rules.LinesOfTableID == "" && len(view.LinesTables) == 0 {
		return nil, model.NewAppError("workspace.table_rules_not_lines", http.StatusBadRequest)
	}

	if appErr := a.checkTableRules(tableID, rules, view); appErr != nil {
		return nil, appErr
	}

	view.Rules.Rules = rules
	if err := a.Store.Workspace.SaveTableRules(ctx, view.Rules); err != nil {
		tlog.Errorw("Failed to save a table's rules", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	a.indexAutoNumber(ctx, tableID, rules)

	return view, nil
}

var tableTotalOps = []string{"SUM", "AVERAGE", "MIN", "MAX"}

// checkTableRules refuses a rule on a field the table does not have, a total
// over a table that does not hold its lines, or a fetch through a field that
// is not a link.
func (a *App) checkTableRules(tableID string, rules model.TableRules, view *model.TableRulesView) *model.AppError {
	invalid := model.NewAppError("workspace.table_rules_invalid", http.StatusBadRequest)

	meta, err := a.Store.Workspace.GetTableHeaderMeta(tableID)
	if err != nil {
		tlog.Errorw("Failed to read a table's fields", "table_id", tableID, "error", err)
		return model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	has := func(m *model.TableHeaderMeta, name string) bool {
		_, ok := m.Fields[name]
		return ok && !model.IsServerKeptColumn(name)
	}

	if n := rules.AutoNumber; n != nil && (!has(meta, n.Field) || n.Padding < 1 || n.Padding > 12 || len(n.Prefix) > 50) {
		return invalid
	}

	for _, f := range rules.FetchFrom {
		if !has(meta, f.Field) || meta.Links[f.LinkField] == "" || f.Col == "" {
			return invalid
		}
	}

	for _, t := range rules.Totals {
		if !has(meta, t.TargetField) || !slices.Contains(tableTotalOps, t.Op) {
			return invalid
		}

		if !slices.ContainsFunc(view.LinesTables, func(r model.WorkspaceTableRules) bool { return r.TableID == t.LinesTableID }) {
			return invalid
		}

		lines, err := a.Store.Workspace.GetTableHeaderMeta(t.LinesTableID)
		if err != nil {
			tlog.Errorw("Failed to read a lines table's fields", "table_id", t.LinesTableID, "error", err)
			return model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
		}

		if _, ok := lines.Fields[t.SourceField]; !ok {
			return invalid
		}
	}

	return nil
}

// indexAutoNumber indexes the numbered column. Without the index numbering
// still works, only slower, so a failure is logged and not reported.
func (a *App) indexAutoNumber(ctx context.Context, tableID string, rules model.TableRules) {
	if rules.AutoNumber == nil {
		return
	}

	name, err := a.Store.Workspace.GetTableName(tableID)
	if err == nil {
		err = a.Store.Workspace.EnsureAutoNumberIndex(ctx, name, rules.AutoNumber.Field)
	}

	if err != nil {
		tlog.Warnw("Failed to index an auto-numbered column", "table_id", tableID, "error", err)
	}
}

// UnmarkLines makes a table's rows independent again. Their places are kept,
// so marking it again keeps their order.
func (a *App) UnmarkLines(ctx context.Context, workspaceID, tableID string, user model.User) (*model.TableRulesView, *model.AppError) {
	if appErr := a.checkTableRulesAccess(ctx, user, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	view, appErr := a.tableRulesView(ctx, workspaceID, tableID)
	if appErr != nil {
		return nil, appErr
	}

	view.Rules.LinesOfTableID, view.Rules.LinesLinkField = "", ""
	if err := a.Store.Workspace.SaveTableRules(ctx, view.Rules); err != nil {
		tlog.Errorw("Failed to unmark a lines table", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	return view, nil
}

// linesDeletedWith are the lines that go with deleted parent rows, as
// subtasks go with their task: the user must be able to delete them, and a
// locked line blocks its parent.
func (a *App) linesDeletedWith(ctx context.Context, user model.User, workspaceID, tableID string, parentIDs []string, isSingleSelect bool) ([]model.RowsDelete, *model.AppError) {
	if isSingleSelect {
		return nil, nil
	}

	lines, err := a.Store.Workspace.GetLinesOf(ctx, tableID, parentIDs)
	if err != nil {
		tlog.Errorw("Failed to find the lines of a deleted row", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
	}

	for i, l := range lines {
		if !a.CanPerformRowAction(user, workspaceID, l.TableID, model.PermissionDeleteTask, model.PermissionDeleteTask) {
			return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}

		locked, err := a.Store.Workspace.AnyRowLocked(ctx, l.TableID, l.TaskIDs)
		if err != nil {
			tlog.Errorw("Failed to check the locks of a deleted row's lines", "workspace_id", workspaceID, "table_id", l.TableID, "error", err)
			return nil, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
		}

		if locked && !a.canEditLockedFields(user, workspaceID, l.TableID) {
			return nil, model.NewAppError("workspace.row_locked", http.StatusForbidden)
		}

		lines[i].Cascades = a.taskDeleteCascades(l.TableID, false)
	}

	return lines, nil
}
