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
	"slices"
	"strconv"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const maxLinesListed = 50

// applyTableRules shows each section its table's totals, numbering, fetched
// values and name, which the app page previews and a submission reads.
func applyTableRules(app *model.WorkspaceApp) {
	own := map[string]model.WorkspaceTableRules{}
	for _, r := range app.TableRules {
		own[r.TableID] = r
	}

	linesOf := func(lines, parent string) bool { return own[lines].LinesOfTableID == parent && parent != "" }

	for i := range app.Sections {
		s := &app.Sections[i]
		table := own[s.TableID]
		setFieldsFromTable(s, table.Rules.SetFields)
		s.LinesOfTableID, s.LinesLinkField = table.LinesOfTableID, table.LinesLinkField

		s.AutoNumberEnabled, s.AutoNumberField, s.AutoNumberPrefix, s.AutoNumberPadding = false, "", "", 0
		if n := table.Rules.AutoNumber; n != nil && n.Field != "" {
			s.AutoNumberEnabled, s.AutoNumberField, s.AutoNumberPrefix, s.AutoNumberPadding = true, n.Field, n.Prefix, n.Padding
		}

		s.NameFillSectionID, s.NameFillField = "", ""
		if n := table.Rules.NameFrom; n != nil && n.Field != "" {
			s.NameFillSectionID, s.NameFillField = s.ID, n.Field
		}

		s.AggregationRules = nil
		for _, t := range table.Rules.Totals {
			j := slices.IndexFunc(app.Sections, func(src model.WorkspaceAppSection) bool {
				return src.TableID == t.LinesTableID && src.SectionType == "repeating"
			})
			if s.SectionType == "form" && j >= 0 && linesOf(t.LinesTableID, s.TableID) {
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
			fields[j].ReadOnly = fields[j].ReadOnly || r.Field != ""
		}

		s.Fields = fields
	}
}

// setFieldsFromTable shows the fields the table's rules set read-only, with
// the formula the app previews them from.
func setFieldsFromTable(s *model.WorkspaceAppSection, rules []model.TableSetField) {
	if len(rules) == 0 {
		return
	}

	s.Fields = slices.Clone(s.Fields)
	for j := range s.Fields {
		k := slices.IndexFunc(rules, func(r model.TableSetField) bool { return r.Field == s.Fields[j].HeaderName })
		if k >= 0 {
			s.Fields[j].ReadOnly = true
			s.Fields[j].SetFormula = &rules[k].Formula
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

	if view.Rules.LinesOfTableID != "" {
		now, err := a.Store.Workspace.CountLines(ctx, tableID)
		if err != nil {
			tlog.Errorw("Failed to count a table's lines", "table_id", tableID, "error", err)
			return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
		}

		view.LinesNow = &now
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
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
		view.LinkFields = append(view.LinkFields, model.TableLinkField{
			Name: name, DisplayName: cmp.Or(display, name), TargetTableID: linked.ParentTableID, Single: meta.SingleLinkFields[name],
		})
	}

	slices.SortFunc(view.LinkFields, func(x, y model.TableLinkField) int { return cmp.Compare(x.DisplayName, y.DisplayName) })

	return view, nil
}

// SaveTableRules sets a table's numbering, fetched values, name and set
// fields, and its totals when another table holds its lines. The rows take
// the fields set at once.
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

	if len(rules.Totals) > 0 && len(view.LinesTables) == 0 {
		return nil, model.NewAppError("workspace.table_rules_not_lines", http.StatusBadRequest)
	}

	if appErr := a.checkTableRules(tableID, rules, view); appErr != nil {
		return nil, appErr
	}

	view.Rules.Rules = rules
	if err := a.Store.Workspace.SaveTableRuleSet(ctx, view.Rules); err != nil {
		tlog.Errorw("Failed to save a table's rules", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	a.indexAutoNumber(ctx, tableID, rules)

	var set []string
	for _, f := range rules.SetFields {
		set = append(set, f.Field)
	}

	a.refreshStoredValues(ctx, workspaceID, tableID, set)

	return view, nil
}

var tableTotalOps = []string{"SUM", "AVERAGE", "MIN", "MAX"}

// valueKinds are the field types a fetch copies, by the kind of value each
// holds.
var valueKinds = map[string]string{
	"text": "text", "number": "number", "decimal": "decimal", "date": "date", "default_date": "date",
	"bool": "bool", "checkbox": "bool", "url": "url",
}

var nameFromTypes = []string{"text", "number", "decimal", "date", "single select"}

// checkTableRules refuses a rule on a field the table does not have or that
// another rule sets, a fetch other than of a value through a link to one
// record into a field that holds it, a total other than of numbers into a
// number, numbering other than of text, a date that reads itself, and a
// name from a field that names nothing. An error names the rule and field.
func (a *App) checkTableRules(tableID string, rules model.TableRules, view *model.TableRulesView) *model.AppError {
	invalid := model.NewAppError("workspace.table_rules_invalid", http.StatusBadRequest)
	failed := func(id string, err error) *model.AppError {
		tlog.Errorw("Failed to read a table's fields", "table_id", id, "error", err)
		return model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(context.Background(), tableID)
	if err != nil {
		return failed(tableID, err)
	}

	has := func(m *model.TableHeaderMeta, name string) bool {
		_, ok := m.Fields[name]
		return ok && !model.IsServerKeptColumn(name)
	}

	refused := func(id, field string) *model.AppError {
		shown := field
		if f, ok := meta.Fields[field]; ok {
			shown = cmp.Or(f.DisplayName, field)
		} else if d := model.SystemFieldData(tableID, field); d != nil {
			shown = d.DisplayName
		}

		return model.NewAppErrorWithParams(id, http.StatusBadRequest, map[string]any{"field": shown})
	}

	set := map[string]bool{}
	setOnce := func(field string) bool {
		if set[field] {
			return false
		}

		set[field] = true
		return true
	}

	if n := rules.AutoNumber; n != nil {
		if !has(meta, n.Field) || n.Padding < 1 || n.Padding > 12 || len(n.Prefix) > 50 {
			return invalid
		}

		if !setOnce(n.Field) {
			return refused("workspace.table_rules_two_on_field", n.Field)
		}

		if meta.Fields[n.Field].FieldType != "text" {
			return refused("workspace.table_rules_number_field", n.Field)
		}
	}

	for _, f := range rules.FetchFrom {
		if !has(meta, f.Field) || f.Col == "" {
			return invalid
		}

		if !setOnce(f.Field) {
			return refused("workspace.table_rules_two_on_field", f.Field)
		}

		target := singleLinkTarget(meta, f.LinkField)
		if target == "" {
			return refused("workspace.table_rules_fetch_link", f.Field)
		}

		linked, err := a.Store.Workspace.GetTableHeaderMeta(context.Background(), target)
		if err != nil {
			return failed(target, err)
		}

		from := valueKind(linked, target, f.Col)
		if from == "" {
			return refused("workspace.table_rules_fetch_col", f.Field)
		}

		if into := valueKind(meta, tableID, f.Field); into != from && into != "text" {
			return refused("workspace.table_rules_fetch_field", f.Field)
		}
	}

	reads := func(r model.TableSetField, field string) bool {
		spec, _ := parseAppFormula(r.Formula)
		return referencesField(spec, field)
	}

	for _, f := range rules.SetFields {
		if !validSetField(f) {
			return invalid
		}

		if !setOnce(f.Field) {
			return refused("workspace.table_rules_two_on_field", f.Field)
		}

		readEachOther := func(o model.TableSetField) bool { return o.Field != f.Field && reads(f, o.Field) && reads(o, f.Field) }
		if reads(f, f.Field) || slices.ContainsFunc(rules.SetFields, readEachOther) {
			return refused("workspace.table_rules_date_reads_itself", f.Field)
		}
	}

	for _, t := range rules.Totals {
		if !has(meta, t.TargetField) || !slices.Contains(tableTotalOps, t.Op) {
			return invalid
		}

		if !slices.ContainsFunc(view.LinesTables, func(r model.WorkspaceTableRules) bool { return r.TableID == t.LinesTableID }) {
			return invalid
		}

		lines, err := a.Store.Workspace.GetTableHeaderMeta(context.Background(), t.LinesTableID)
		if err != nil {
			return failed(t.LinesTableID, err)
		}

		source, ok := lines.Fields[t.SourceField]
		if !ok {
			return invalid
		}

		if !setOnce(t.TargetField) {
			return refused("workspace.table_rules_two_on_field", t.TargetField)
		}

		numbers := []string{"number", "decimal"}
		if !slices.Contains(numbers, meta.Fields[t.TargetField].FieldType) || !slices.Contains(append(numbers, "calculations"), source.FieldType) {
			return refused("workspace.table_rules_total_field", t.TargetField)
		}
	}

	if n := rules.NameFrom; n != nil {
		if n.Field == "name" || !has(meta, n.Field) && meta.Links[n.Field] == "" {
			return invalid
		}

		if !slices.Contains(nameFromTypes, meta.Fields[n.Field].FieldType) && singleLinkTarget(meta, n.Field) == "" {
			return refused("workspace.table_rules_name_field", n.Field)
		}
	}

	return nil
}

// checkLinkNotInRules refuses letting a link pick many records while the
// table fetches or names through it, which need one.
func (a *App) checkLinkNotInRules(ctx context.Context, tableID, field string) *model.AppError {
	all, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Errorw("Failed to read a table's rules", "table_id", tableID, "error", err)
		return model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
	}

	i := slices.IndexFunc(all, func(r model.WorkspaceTableRules) bool { return r.TableID == tableID })
	if i < 0 {
		return nil
	}

	rules := all[i].Rules
	used := slices.ContainsFunc(rules.FetchFrom, func(f model.TableFetchRule) bool { return f.LinkField == field })
	if used || rules.NameFrom != nil && rules.NameFrom.Field == field {
		return model.NewAppError("workspace.link_used_by_rules", http.StatusConflict)
	}

	return nil
}

// singleLinkTarget is the table a link field picks one record of; "" for a
// field that is no link, a dropdown, or a link to many.
func singleLinkTarget(m *model.TableHeaderMeta, name string) string {
	linked := m.LinkedTables[m.Links[name]]
	if m.Fields[name].FieldType != "link" || linked.SingleSelect || !m.SingleLinkFields[name] {
		return ""
	}

	return linked.ParentTableID
}

// valueKind is the kind of value a live field holds that a fetch copies, ""
// for a field that holds no such value: a link, dropdown, file, calculation
// or a column only the server writes.
func valueKind(m *model.TableHeaderMeta, tableID, name string) string {
	if model.IsServerKeptColumn(name) {
		return ""
	}

	if f, ok := m.Fields[name]; ok {
		return valueKinds[f.FieldType]
	}

	if d := model.SystemFieldData(tableID, name); d != nil {
		return valueKinds[d.FieldType]
	}

	return ""
}

// validSetField answers whether a set-field rule sets a field a rule may,
// from an Advanced formula that reads.
func validSetField(f model.TableSetField) bool {
	if !slices.Contains(model.SetFieldTargets, f.Field) || f.Formula.Type != "expression" || !f.Formula.IsValid() {
		return false
	}

	_, ok := parseAppExpression(f.Formula.Source)

	return ok
}

const setFieldPreviewRows = 5

// PreviewSetField works a set-field rule out for the table's first rows
// with the engine a save uses, without saving anything.
func (a *App) PreviewSetField(ctx context.Context, workspaceID, tableID string, rule model.TableSetField, user model.User) ([]model.SetFieldPreview, *model.AppError) {
	if appErr := a.checkTableRulesAccess(ctx, user, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	if !validSetField(rule) {
		return nil, model.NewAppError("workspace.table_rules_invalid", http.StatusBadRequest)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	name, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to read a table's name", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	rows, err := a.Store.Workspace.GetTableRowsPage(ctx, name, a.rowScope(user, workspaceID, tableID), nil, setFieldPreviewRows)
	if err != nil {
		tlog.Errorw("Failed to read a table's rows to preview a rule", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	rules := documentRules{a}
	for i, calculated := range rules.Calculate(ctx, tableID, rows) {
		for field, v := range calculated {
			rows[i][field] = v
		}
	}

	nameHidden := a.restrictedFieldsFor(user, workspaceID, tableID)["name"] == model.FieldAccessHidden
	previews := make([]model.SetFieldPreview, len(rows))
	for i, set := range rules.SetFields(ctx, tableID, []model.TableSetField{rule}, rows) {
		previews[i] = model.SetFieldPreview{ID: fmt.Sprint(rows[i]["id"])}
		if !nameHidden {
			previews[i].Name = fmt.Sprint(cmp.Or(rows[i]["name"], any("")))
		}

		if day, ok := set[rule.Field].(string); ok {
			previews[i].Day = day
		}
	}

	return previews, nil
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

// UnmarkLines makes a table's rows independent again, and its parent's
// totals over them go. Their places are kept, so marking it again keeps
// their order.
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

	if err := a.Store.Workspace.UnmarkLines(ctx, view.Rules); err != nil {
		tlog.Errorw("Failed to unmark a lines table", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	view.Rules.LinesOfTableID, view.Rules.LinesLinkField = "", ""

	return view, nil
}

// linesConversion is a conversion worked out: what the preview shows and
// what applying it writes.
type linesConversion struct {
	preview model.LinesConvertPreview
	write   model.LinesConversionWrite
}

// PreviewLinesConversion shows what marking a table as the lines of another
// would copy, place and change, without writing anything.
func (a *App) PreviewLinesConversion(ctx context.Context, workspaceID, tableID string, req model.LinesConvertRequest, user model.User) (*model.LinesConvertPreview, *model.AppError) {
	started := time.Now()

	c, appErr := a.workOutLinesConversion(ctx, workspaceID, tableID, req, user)
	if appErr != nil {
		return nil, appErr
	}

	c.preview.Took = time.Since(started).Milliseconds()

	return &c.preview, nil
}

const linesConversionTimeout = 10 * time.Minute

// ConvertLines marks a table as the lines of another: it copies the apps'
// rules to the tables, places each line it can under its parent in its
// current order, and sets the parents' totals.
func (a *App) ConvertLines(ctx context.Context, workspaceID, tableID string, req model.LinesConvertRequest, user model.User) (*model.LinesConvertPreview, *model.AppError) {
	started := time.Now()

	c, appErr := a.workOutLinesConversion(ctx, workspaceID, tableID, req, user)
	if appErr != nil {
		return nil, appErr
	}

	// A conversion of a large table outlasts a request's usual time.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), linesConversionTimeout)
	defer cancel()

	if err := a.Store.Workspace.ApplyLinesConversion(ctx, c.write); err != nil {
		tlog.Errorw("Failed to convert a lines table", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	a.footers.tableWritten(c.write.Query.TableID, c.write.Query.ParentTableID)

	for _, r := range c.write.Rules {
		a.indexAutoNumber(ctx, r.TableID, r.Rules)
	}

	a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, []string{})

	c.preview.Took = time.Since(started).Milliseconds()

	return &c.preview, nil
}

func (a *App) workOutLinesConversion(ctx context.Context, workspaceID, tableID string, req model.LinesConvertRequest, user model.User) (*linesConversion, *model.AppError) {
	if appErr := a.checkLinesConversionAccess(ctx, user, workspaceID, tableID, req.LinesOfTableID); appErr != nil {
		return nil, appErr
	}

	return a.linesConversionFor(ctx, workspaceID, tableID, req)
}

func (a *App) checkLinesConversionAccess(ctx context.Context, user model.User, workspaceID, tableID, linesOfTableID string) *model.AppError {
	if appErr := a.checkTableRulesAccess(ctx, user, workspaceID, tableID); appErr != nil {
		return appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return a.CheckTableInWorkspace(ctx, workspaceID, linesOfTableID)
}

// linesConversionFor works out a conversion, with the totals the parent
// table keeps over the lines.
func (a *App) linesConversionFor(ctx context.Context, workspaceID, tableID string, req model.LinesConvertRequest) (*linesConversion, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	failed := func(what string, err error) *model.AppError {
		tlog.Errorw("Failed to work out a lines conversion: "+what, "table_id", tableID, "error", err)
		return model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	invalid := model.NewAppError("workspace.table_rules_invalid", http.StatusBadRequest)
	view, appErr := a.tableRulesView(ctx, workspaceID, tableID)
	if appErr != nil {
		return nil, appErr
	}

	parentView, appErr := a.tableRulesView(ctx, workspaceID, req.LinesOfTableID)
	if appErr != nil {
		return nil, appErr
	}

	i := slices.IndexFunc(view.LinkFields, func(f model.TableLinkField) bool { return f.Name == req.LinkField })
	switch {
	case req.LinesOfTableID == tableID, i < 0, view.LinkFields[i].TargetTableID != req.LinesOfTableID:
		return nil, invalid
	case view.Rules.LinesOfTableID != "" && view.Rules.LinesOfTableID != req.LinesOfTableID:
		return nil, invalid
	case parentView.Rules.LinesOfTableID == tableID:
		return nil, invalid
	}

	if appErr := a.checkLinesDepth(ctx, tableID, req.LinesOfTableID); appErr != nil {
		return nil, appErr
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil {
		return nil, failed("fields", err)
	}

	q := model.LinesQuery{TableID: tableID, ParentTableID: req.LinesOfTableID, LinkTableID: meta.Links[req.LinkField]}
	if q.TableName, err = a.Store.Workspace.GetTableName(tableID); err != nil {
		return nil, failed("table", err)
	}

	if q.ParentTableName, err = a.Store.Workspace.GetTableName(req.LinesOfTableID); err != nil {
		return nil, failed("parent table", err)
	}

	if q.LinkTableName, err = a.Store.Workspace.GetTableName(q.LinkTableID); err != nil {
		return nil, failed("link table", err)
	}

	name := a.fieldNames(ctx, workspaceID)
	c := &linesConversion{}
	lineRules := view.Rules
	lineRules.WorkspaceID, lineRules.LinesOfTableID, lineRules.LinesLinkField = workspaceID, req.LinesOfTableID, req.LinkField
	lineRules.ConvertedAt, lineRules.Conversion = time.Now().Unix(), &c.preview
	parentRules := parentView.Rules
	parentRules.WorkspaceID = workspaceID

	var totals []model.TableTotalRule
	for _, t := range parentRules.Rules.Totals {
		if t.LinesTableID == tableID {
			totals = append(totals, t)
			q.SourceFields = append(q.SourceFields, t.SourceField)
			q.TargetFields = append(q.TargetFields, t.TargetField)
		}
	}

	q.SourceFields, q.TargetFields = slices.Compact(slices.Sorted(slices.Values(q.SourceFields))), slices.Compact(slices.Sorted(slices.Values(q.TargetFields)))

	snap, err := a.Store.Workspace.ReadLinesSnapshot(ctx, q)
	if err != nil {
		return nil, failed("lines", err)
	}

	c.write = model.LinesConversionWrite{Query: q, NewLinks: map[string]string{}, Totals: map[string]map[string]string{}, Rules: []model.WorkspaceTableRules{lineRules, parentRules}}
	placed := placeLines(snap, &c.preview, &c.write)
	sumLines(snap, placed, totals, func(field string) string { return name(req.LinesOfTableID, field) }, &c.preview, &c.write)

	return c, nil
}

// checkLinesDepth refuses marking a table as the lines of parentID when its
// lines would come round to it again, through any number of tables, or nest
// deeper than a document's save works out.
func (a *App) checkLinesDepth(ctx context.Context, tableID, parentID string) *model.AppError {
	linesOf := func(ids []string) ([]model.WorkspaceTableRules, *model.AppError) {
		rules, err := a.Store.Workspace.GetTableRules(ctx, ids)
		if err != nil {
			tlog.Errorw("Failed to read the tables' lines marks", "table_id", tableID, "error", err)
			return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
		}

		return rules, nil
	}

	// The save needs a round beyond the last level of lines to find none left.
	tooDeep := model.NewAppError("workspace.lines_too_deep", http.StatusBadRequest)
	levels := 1
	for id := parentID; id != ""; levels++ {
		if id == tableID {
			return model.NewAppError("workspace.lines_cycle", http.StatusBadRequest)
		}

		if levels >= model.MaxDocumentDepth {
			return tooDeep
		}

		rules, appErr := linesOf([]string{id})
		if appErr != nil {
			return appErr
		}

		i := slices.IndexFunc(rules, func(r model.WorkspaceTableRules) bool { return r.TableID == id })
		id = ""
		if i >= 0 {
			id = rules[i].LinesOfTableID
		}
	}

	for ids := []string{tableID}; len(ids) > 0; levels++ {
		if levels >= model.MaxDocumentDepth {
			return tooDeep
		}

		rules, appErr := linesOf(ids)
		if appErr != nil {
			return appErr
		}

		var next []string
		for _, r := range rules {
			if slices.Contains(ids, r.LinesOfTableID) {
				next = append(next, r.TableID)
			}
		}

		ids = next
	}

	return nil
}

// placeLines gives each line its parent, from its link or, failing that, the
// app's submission that added it; lines already placed keep their place. A
// line with no parent or two stays out, listed.
func placeLines(snap *model.LinesSnapshot, preview *model.LinesConvertPreview, write *model.LinesConversionWrite) map[string][]model.LineRow {
	last := map[string]int{}
	for _, p := range snap.Positions {
		last[p.ParentID] = max(last[p.ParentID], p.Position)
	}

	placed := map[string][]model.LineRow{}
	preview.Lines = len(snap.Lines)
	preview.NoParent, preview.TwoParents = []model.LineProblem{}, []model.LineProblem{}
	for _, line := range snap.Lines {
		if p, ok := snap.Positions[line.ID]; ok {
			if _, live := snap.Parents[p.ParentID]; live {
				placed[p.ParentID] = append(placed[p.ParentID], line)
				continue
			}
		}

		parents := slices.Clone(snap.Linked[line.ID])
		for _, id := range snap.Submitted[line.ID] {
			if !slices.Contains(parents, id) {
				parents = append(parents, id)
			}
		}

		problem := model.LineProblem{ID: line.ID, Name: line.Name}
		switch len(parents) {
		case 0:
			preview.NoParentCount++
			if len(preview.NoParent) < maxLinesListed {
				preview.NoParent = append(preview.NoParent, problem)
			}

			continue
		case 1:
		default:
			preview.TwoParentsCount++
			if len(preview.TwoParents) < maxLinesListed {
				preview.TwoParents = append(preview.TwoParents, problem)
			}

			continue
		}

		parent := parents[0]
		last[parent]++
		write.Positions = append(write.Positions, model.LinePosition{RowID: line.ID, TableID: write.Query.TableID, ParentID: parent, Position: last[parent]})
		if !slices.Contains(snap.Linked[line.ID], parent) {
			write.NewLinks[line.ID] = parent
		}

		placed[parent] = append(placed[parent], line)
	}

	for _, lines := range placed {
		preview.Placed += len(lines)
	}

	return placed
}

// sumLines works out each parent's totals over its placed lines, as an app
// submission does, and lists the parents whose totals change.
func sumLines(snap *model.LinesSnapshot, placed map[string][]model.LineRow, totals []model.TableTotalRule, name func(field string) string, preview *model.LinesConvertPreview, write *model.LinesConversionWrite) {
	preview.ChangedTotals = []model.LinesTotalChange{}
	parents := slices.Collect(maps.Values(snap.Parents))
	slices.SortFunc(parents, func(x, y model.LineRow) int {
		return cmp.Or(cmp.Compare(x.CreatedAt, y.CreatedAt), cmp.Compare(x.ID, y.ID))
	})

	for _, parent := range parents {
		changed := false
		for _, t := range totals {
			values := make([]float64, 0, len(placed[parent.ID]))
			for _, line := range placed[parent.ID] {
				values = append(values, toFloatValue(line.Values[t.SourceField]))
			}

			total := math.Round(reduceAggregateValues(t.Op, values)*100) / 100
			old := parent.Values[t.TargetField]
			if (old == "" && total == 0) || math.Abs(toFloatValue(old)-total) < 0.005 && old != "" {
				continue
			}

			if write.Totals[parent.ID] == nil {
				write.Totals[parent.ID] = map[string]string{}
			}

			write.Totals[parent.ID][t.TargetField] = strconv.FormatFloat(total, 'f', -1, 64)
			changed = true
			if len(preview.ChangedTotals) < maxLinesListed {
				preview.ChangedTotals = append(preview.ChangedTotals, model.LinesTotalChange{
					ID: parent.ID, Name: parent.Name, Field: name(t.TargetField), Old: old, New: fmt.Sprintf("%.2f", total),
				})
			}
		}

		if changed {
			preview.ChangedTotalsCount++
		}
	}
}

// fieldNames gives the shown name of a table's field, reading each table's
// fields once.
func (a *App) fieldNames(ctx context.Context, workspaceID string) func(tableID, field string) string {
	tables := map[string]map[string]string{}

	return func(tableID, field string) string {
		shown, ok := tables[tableID]
		if !ok {
			shown = map[string]string{}
			fields, err := a.Store.Workspace.GetTableFieldsForApp(ctx, workspaceID, tableID)
			if err != nil {
				tlog.Warnw("Failed to read the field names of a table", "table_id", tableID, "error", err)
			}

			for _, f := range fields {
				shown[f.Name] = f.DisplayName
			}

			tables[tableID] = shown
		}

		sys := ""
		if d := model.SystemFieldData(tableID, field); d != nil {
			sys = d.DisplayName
		}

		return cmp.Or(shown[field], sys, field)
	}
}

// linesBelow are the lines of the rows at every depth, as lines may have
// lines of their own, each table's with the subtasks of its lines.
func (a *App) linesBelow(ctx context.Context, tableID string, rowIDs []string) ([]model.RowsDelete, error) {
	var all []model.RowsDelete
	walked := map[string]bool{tableID: true}
	level := []model.RowsDelete{{TableID: tableID, TaskIDs: rowIDs}}

	for len(level) > 0 {
		var next []model.RowsDelete
		for _, parents := range level {
			lines, err := a.Store.Workspace.GetLinesOf(ctx, parents.TableID, parents.TaskIDs)
			if err != nil {
				return nil, err
			}

			for _, l := range lines {
				if walked[l.TableID] {
					continue
				}

				walked[l.TableID] = true

				subtasks, err := a.Store.Workspace.GetSubtasksOf(ctx, l.TableName, l.TaskIDs)
				if err != nil {
					return nil, err
				}

				l.TaskIDs = append(l.TaskIDs, subtasks...)
				next = append(next, l)
			}
		}

		all = append(all, next...)
		level = next
	}

	return all, nil
}

// linesDeletedWith are the lines that go with deleted parent rows, as
// subtasks go with their task: the user must be able to delete them and see
// them all, and a locked line blocks its parent.
func (a *App) linesDeletedWith(ctx context.Context, user model.User, workspaceID, tableID string, parentIDs []string, isSingleSelect bool) ([]model.RowsDelete, *model.AppError) {
	if isSingleSelect {
		return nil, nil
	}

	lines, err := a.linesBelow(ctx, tableID, parentIDs)
	if err != nil {
		tlog.Errorw("Failed to find the lines of a deleted row", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
	}

	for i, l := range lines {
		if !a.CanPerformRowAction(user, workspaceID, l.TableID, model.PermissionDeleteTask, model.PermissionDeleteTask) {
			return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}

		if access := a.rowScope(user, workspaceID, l.TableID); access.SQL != "" {
			visible, err := a.Store.Workspace.RowsMatching(ctx, l.TableName, l.TaskIDs, access)
			if err != nil {
				tlog.Errorw("Failed to check the lines a deleted row's user sees", "workspace_id", workspaceID, "table_id", l.TableID, "error", err)
				return nil, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
			}

			if len(visible) != len(l.TaskIDs) {
				return nil, model.NewAppError("workspace.lines_not_all_visible", http.StatusForbidden)
			}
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

// maxLinesCountRows bounds the rows one count of lines may name.
const maxLinesCountRows = 1000

// CountLinesDeletedWith is how many lines would go with the rows, and their
// subtasks, if the user deleted them, for the delete dialog to say so.
func (a *App) CountLinesDeletedWith(ctx context.Context, workspaceID, tableID string, taskIDs []string, user model.User) (int, *model.AppError) {
	if len(taskIDs) > maxLinesCountRows {
		return 0, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionDeleteTask, model.PermissionDeleteTask) {
		return 0, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	tableName, isSingleSelect, err := a.Store.Workspace.GetTableMeta(tableID)
	if err != nil {
		tlog.Errorw("Failed to get the table of a lines count", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return 0, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	if isSingleSelect {
		return 0, nil
	}

	all := slices.Clone(taskIDs)
	for _, id := range taskIDs {
		if appErr := a.requireTaskAccess(user, workspaceID, tableID, id); appErr != nil {
			return 0, appErr
		}

		subtasks, err := a.Store.Workspace.GetSubtaskIDs(ctx, tableName, id, nil, model.SQLFilter{})
		if err != nil {
			tlog.Errorw("Failed to find the subtasks of a lines count", "workspace_id", workspaceID, "table_id", tableID, "error", err)
			return 0, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
		}

		all = append(all, subtasks...)
	}

	lines, err := a.linesBelow(ctx, tableID, all)
	if err != nil {
		tlog.Errorw("Failed to count the lines of rows", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return 0, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	count := 0
	for _, l := range lines {
		seen, err := a.seenLines(ctx, user, workspaceID, l)
		if err != nil {
			tlog.Errorw("Failed to count the lines of rows", "workspace_id", workspaceID, "table_id", l.TableID, "error", err)
			return 0, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
		}

		count += seen
	}

	return count, nil
}

// seenLines counts the lines among l the user may see: none of a table their
// roles do not show them, and of one they see, those their row rules leave.
func (a *App) seenLines(ctx context.Context, user model.User, workspaceID string, l model.RowsDelete) (int, error) {
	if !a.canReadTable(ctx, user, workspaceID, l.TableID) {
		return 0, nil
	}

	scope := a.rowScope(user, workspaceID, l.TableID)
	if scope.SQL == "" {
		return len(l.TaskIDs), nil
	}

	rows, err := a.Store.Workspace.GetTasksByIDs(ctx, l.TableName, l.TaskIDs, scope)

	return len(rows), err
}

// BackfillLinePositionDates dates the places that came before their parent's
// date was kept with them, which lets a grid of lines read its page from an
// index. It runs beside the server, and does nothing when none is left; until
// it has run the grid works the order out the slower way.
func (a *App) BackfillLinePositionDates() {
	if err := a.Store.Workspace.BackfillLinePositionDates(context.Background()); err != nil {
		tlog.Errorw("Failed to date the places of lines", "error", err)
	}
}

// convertSavedAppLines converts the tables a saved app adds lines to, as the
// first start after the update did for the apps it found, where the user who
// saved it may convert them by hand. The app is saved whatever happens, so a
// failure is only logged.
func (a *App) convertSavedAppLines(ctx context.Context, appID string, user model.User) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), linesConversionTimeout)
	defer cancel()

	if err := a.convertAppLines(ctx, appID, &user); err != nil {
		tlog.Errorw("Failed to make an app's tables lines of their parent", "app_id", appID, "error", err)
	}
}

// convertAppLines converts the tables of one app, or of every app when appID
// is empty, that no conversion has touched yet. A table that is the lines
// of several tables' forms, that an app also fills as a form of its own, or
// that links to its parent through more than one field, is left as it is
// and logged: deleting a parent would delete rows that may not be lines.
func (a *App) convertAppLines(ctx context.Context, appID string, user *model.User) error {
	pairs, err := a.Store.Workspace.GetAppLinePairs(ctx, appID)
	if err != nil {
		return err
	}

	parents := map[string][]model.AppLinePair{}
	var tables []string
	for _, p := range pairs {
		if parents[p.TableID] == nil {
			tables = append(tables, p.TableID)
		}

		if !slices.ContainsFunc(parents[p.TableID], func(q model.AppLinePair) bool { return q.ParentTableID == p.ParentTableID }) {
			parents[p.TableID] = append(parents[p.TableID], p)
		}
	}

	for _, tableID := range tables {
		if len(parents[tableID]) > 1 {
			tlog.Warnw("Left a table as it is: apps add its rows as lines of more than one table", "table_id", tableID)
			continue
		}

		if parents[tableID][0].FilledAsForm {
			tlog.Warnw("Left a table as it is: an app also fills it as a form of its own", "table_id", tableID)
			continue
		}

		if user != nil {
			p := parents[tableID][0]
			if appErr := a.checkLinesConversionAccess(ctx, *user, p.WorkspaceID, p.TableID, p.ParentTableID); appErr != nil {
				tlog.Infow("Left a table as it is: the user who saved the app may not convert it to lines", "table_id", tableID, "user_id", user.ID)
				continue
			}
		}

		if err := a.convertLinesOnce(ctx, parents[tableID][0]); err != nil {
			return err
		}
	}

	return nil
}

func (a *App) convertLinesOnce(ctx context.Context, p model.AppLinePair) error {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{p.TableID, p.ParentTableID})
	if err != nil {
		return err
	}

	for _, r := range rules {
		if r.TableID == p.TableID && (r.LinesOfTableID != "" || r.ConvertedAt > 0) {
			return nil
		}

		if r.TableID == p.ParentTableID && r.LinesOfTableID == p.TableID {
			tlog.Warnw("Left a table as it is: its parent table is already marked as its lines", "table_id", p.TableID, "parent_table_id", p.ParentTableID)
			return nil
		}
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, p.TableID)
	if err != nil {
		return err
	}

	var links []string
	for name, linkID := range meta.Links {
		if linked := meta.LinkedTables[linkID]; !linked.SingleSelect && linked.ParentTableID == p.ParentTableID {
			links = append(links, name)
		}
	}

	if len(links) != 1 {
		tlog.Warnw("Left a table as it is: it does not link to its parent table through exactly one field", "table_id", p.TableID, "parent_table_id", p.ParentTableID, "links", len(links))
		return nil
	}

	started := time.Now()
	c, appErr := a.linesConversionFor(ctx, p.WorkspaceID, p.TableID, model.LinesConvertRequest{LinesOfTableID: p.ParentTableID, LinkField: links[0]})
	if appErr != nil {
		tlog.Warnw("Left a table as it is: its conversion to lines could not be worked out", "table_id", p.TableID, "error", appErr.ID)
		return nil
	}

	// A row linked to two parents is no line: once its table is marked, the
	// links that made it so are refused, and a save that writes them fails.
	if c.preview.TwoParentsCount > 0 {
		tlog.Warnw("Left a table as it is: some of its rows link to more than one row of its parent table",
			"table_id", p.TableID, "parent_table_id", p.ParentTableID, "two_parents", c.preview.TwoParentsCount)
		return nil
	}

	c.preview.Took = time.Since(started).Milliseconds()
	if err := a.Store.Workspace.ApplyLinesConversion(ctx, c.write); err != nil {
		return err
	}

	for _, r := range c.write.Rules {
		a.indexAutoNumber(ctx, r.TableID, r.Rules)
	}

	log := tlog.Infow
	if c.preview.NoParentCount+c.preview.TwoParentsCount+c.preview.ChangedTotalsCount > 0 {
		log = tlog.Warnw
	}

	log("Made a table the lines of its parent table; its table settings list what to check",
		"table_id", p.TableID, "parent_table_id", p.ParentTableID, "lines", c.preview.Lines, "placed", c.preview.Placed,
		"no_parent", c.preview.NoParentCount, "two_parents", c.preview.TwoParentsCount,
		"changed_totals", c.preview.ChangedTotalsCount, "took_ms", time.Since(started).Milliseconds())

	return nil
}
