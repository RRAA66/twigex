// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const maxLinesListed = 50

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
		setFieldsFromTable(s, own[s.TableID].Rules.SetFields)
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

	if view.Rules.LinesOfTableID != "" {
		now, err := a.Store.Workspace.CountLines(ctx, tableID)
		if err != nil {
			tlog.Errorw("Failed to count a table's lines", "table_id", tableID, "error", err)
			return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
		}

		view.LinesNow = &now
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
// that holds lines or whose lines another table holds, and the fields any
// table's rules set. The rows take the fields set at once.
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

	ruled := view.Rules.LinesOfTableID != "" || len(view.LinesTables) > 0
	if !ruled && (rules.AutoNumber != nil || len(rules.Totals) > 0 || len(rules.FetchFrom) > 0) {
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

	var set []string
	for _, f := range rules.SetFields {
		set = append(set, f.Field)
	}

	a.refreshStoredValues(ctx, workspaceID, tableID, set)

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

	for i, f := range rules.SetFields {
		if !validSetField(f) || slices.ContainsFunc(rules.SetFields[:i], func(o model.TableSetField) bool { return o.Field == f.Field }) {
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

	rows, err := a.Store.Workspace.GetTableRowsPage(ctx, name, model.SQLFilter{}, nil, setFieldPreviewRows)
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

	previews := make([]model.SetFieldPreview, len(rows))
	for i, set := range rules.SetFields(ctx, tableID, []model.TableSetField{rule}, rows) {
		previews[i] = model.SetFieldPreview{ID: fmt.Sprint(rows[i]["id"]), Name: fmt.Sprint(cmp.Or(rows[i]["name"], any("")))}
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

// ConvertLines marks a table as the lines of another: it copies the apps'
// rules to the tables, places each line it can under its parent in its
// current order, and sets the parents' totals.
func (a *App) ConvertLines(ctx context.Context, workspaceID, tableID string, req model.LinesConvertRequest, user model.User) (*model.LinesConvertPreview, *model.AppError) {
	started := time.Now()

	c, appErr := a.workOutLinesConversion(ctx, workspaceID, tableID, req, user)
	if appErr != nil {
		return nil, appErr
	}

	if !c.preview.Ready {
		return nil, model.NewAppError("workspace.lines_convert_choose", http.StatusBadRequest)
	}

	// A conversion of a large table outlasts a request's usual time.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	defer cancel()

	if err := a.Store.Workspace.ApplyLinesConversion(ctx, c.write); err != nil {
		tlog.Errorw("Failed to convert a lines table", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	for _, r := range c.write.Rules {
		a.indexAutoNumber(ctx, r.TableID, r.Rules)
	}

	c.preview.Took = time.Since(started).Milliseconds()

	return &c.preview, nil
}

func (a *App) workOutLinesConversion(ctx context.Context, workspaceID, tableID string, req model.LinesConvertRequest, user model.User) (*linesConversion, *model.AppError) {
	if appErr := a.checkTableRulesAccess(ctx, user, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, req.LinesOfTableID); appErr != nil {
		return nil, appErr
	}

	return a.linesConversionFor(ctx, workspaceID, tableID, req, false)
}

// linesConversionFor works out a conversion. Where apps differ on a rule and
// no winner is picked, latestWins picks the app saved last.
func (a *App) linesConversionFor(ctx context.Context, workspaceID, tableID string, req model.LinesConvertRequest, latestWins bool) (*linesConversion, *model.AppError) {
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

	meta, err := a.Store.Workspace.GetTableHeaderMeta(tableID)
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

	apps, err := a.Store.Workspace.GetAppsUsingTables(ctx, []string{tableID, req.LinesOfTableID})
	if err != nil {
		return nil, failed("apps", err)
	}

	name := a.fieldNames(ctx, workspaceID)
	c := &linesConversion{}
	c.preview.Rules = linesRuleChoices(apps, tableID, req.LinesOfTableID, req.Winners, name, latestWins)
	c.preview.Ready = !slices.ContainsFunc(c.preview.Rules, func(r model.LinesRuleChoice) bool { return r.Chosen == "" })

	lineRules := view.Rules
	lineRules.WorkspaceID, lineRules.LinesOfTableID, lineRules.LinesLinkField = workspaceID, req.LinesOfTableID, req.LinkField
	lineRules.ConvertedAt, lineRules.Conversion = time.Now().Unix(), &c.preview
	parentRules := parentView.Rules
	parentRules.WorkspaceID = workspaceID
	for _, choice := range c.preview.Rules {
		chosen := choice.Options[slices.IndexFunc(choice.Options, func(o model.LinesRuleOption) bool { return o.SectionID == choice.Chosen })].Rules
		into := &lineRules.Rules
		if choice.TableID == req.LinesOfTableID {
			into = &parentRules.Rules
		}

		switch {
		case strings.HasPrefix(choice.Kind, "totals"):
			into.Totals = slices.DeleteFunc(into.Totals, func(t model.TableTotalRule) bool { return t.LinesTableID == tableID })
			into.Totals = append(into.Totals, chosen.Totals...)
		case strings.HasPrefix(choice.Kind, "auto_number"):
			into.AutoNumber = chosen.AutoNumber
		case strings.HasPrefix(choice.Kind, "fetch_from"):
			into.FetchFrom = chosen.FetchFrom
		}
	}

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

type foundRules struct {
	kind    string
	rules   model.TableRules
	summary []string
}

// linesRuleChoices lists, by kind of rule and table, each distinct version
// of it the apps' sections on the two tables have, and the one a conversion
// copies: the only one, or the winner picked.
func linesRuleChoices(apps []model.WorkspaceApp, tableID, parentTableID string, winners map[string]string, name func(tableID, field string) string, latestWins bool) []model.LinesRuleChoice {
	slices.SortStableFunc(apps, func(x, y model.WorkspaceApp) int { return cmp.Compare(x.Name, y.Name) })

	choices := map[string]*model.LinesRuleChoice{}
	seen := map[string]bool{}
	for _, app := range apps {
		for _, s := range app.Sections {
			if s.TableID != tableID && s.TableID != parentTableID {
				continue
			}

			for _, found := range sectionRules(app, s, tableID, parentTableID, name) {
				key := found.kind + ":" + s.TableID
				if choices[key] == nil {
					choices[key] = &model.LinesRuleChoice{Kind: key, TableID: s.TableID}
				}

				raw, _ := json.Marshal(found.rules)
				if seen[key+string(raw)] {
					continue
				}

				seen[key+string(raw)] = true
				choices[key].Options = append(choices[key].Options, model.LinesRuleOption{
					SectionID: s.ID, AppName: app.Name, AppUpdatedAt: app.UpdatedAt, SectionName: s.Name, Summary: found.summary, Rules: found.rules,
				})
			}
		}
	}

	list := make([]model.LinesRuleChoice, 0, len(choices))
	for _, key := range slices.Sorted(maps.Keys(choices)) {
		choice := *choices[key]
		isOption := func(o model.LinesRuleOption) bool { return o.SectionID == winners[key] }
		switch {
		case len(choice.Options) == 1:
			choice.Chosen = choice.Options[0].SectionID
		case slices.ContainsFunc(choice.Options, isOption):
			choice.Chosen = winners[key]
		case latestWins:
			latest := slices.MaxFunc(choice.Options, func(x, y model.LinesRuleOption) int { return cmp.Compare(x.AppUpdatedAt, y.AppUpdatedAt) })
			choice.Chosen = latest.SectionID
		}

		list = append(list, choice)
	}

	return list
}

// sectionRules are the rules an app section keeps that a table would keep
// once its rows are lines: numbering, fetched values and, on a form of the
// parent table, totals over the lines.
func sectionRules(app model.WorkspaceApp, s model.WorkspaceAppSection, tableID, parentTableID string, name func(tableID, field string) string) []foundRules {
	var found []foundRules
	if s.AutoNumberEnabled && s.AutoNumberField != "" && !model.IsServerKeptColumn(s.AutoNumberField) {
		n := &model.TableAutoNumber{Field: s.AutoNumberField, Prefix: s.AutoNumberPrefix, Padding: cmp.Or(s.AutoNumberPadding, 4)}
		found = append(found, foundRules{kind: "auto_number", rules: model.TableRules{AutoNumber: n}, summary: []string{
			fmt.Sprintf("%s: %s%0*d", name(s.TableID, n.Field), n.Prefix, n.Padding, 1),
		}})
	}

	var fetch foundRules
	for _, f := range s.Fields {
		if f.FetchFromField == "" || f.FetchFromCol == "" || model.IsServerKeptColumn(f.HeaderName) {
			continue
		}

		fetch.rules.FetchFrom = append(fetch.rules.FetchFrom, model.TableFetchRule{Field: f.HeaderName, LinkField: f.FetchFromField, Col: f.FetchFromCol})

		target := ""
		if i := slices.IndexFunc(s.Fields, func(l model.WorkspaceAppSectionField) bool { return l.HeaderName == f.FetchFromField }); i >= 0 {
			target = s.Fields[i].ParentTableID
		}

		fetch.summary = append(fetch.summary, fmt.Sprintf("%s ← %s › %s", name(s.TableID, f.HeaderName), name(s.TableID, f.FetchFromField), name(target, f.FetchFromCol)))
	}

	if len(fetch.rules.FetchFrom) > 0 {
		fetch.kind = "fetch_from"
		found = append(found, fetch)
	}

	if s.TableID != parentTableID || s.SectionType != "form" {
		return found
	}

	var totals foundRules
	for _, r := range s.AggregationRules {
		i := slices.IndexFunc(app.Sections, func(src model.WorkspaceAppSection) bool { return src.ID == r.SourceSectionID })
		if i < 0 || app.Sections[i].TableID != tableID || model.IsServerKeptColumn(r.TargetField) {
			continue
		}

		op := r.Op
		if !slices.Contains(tableTotalOps, op) {
			op = "SUM"
		}

		totals.rules.Totals = append(totals.rules.Totals, model.TableTotalRule{TargetField: r.TargetField, LinesTableID: tableID, SourceField: r.SourceField, Op: op})
		totals.summary = append(totals.summary, fmt.Sprintf("%s = %s(%s)", name(parentTableID, r.TargetField), op, name(tableID, r.SourceField)))
	}

	if len(totals.rules.Totals) > 0 {
		totals.kind = "totals"
		found = append(found, totals)
	}

	return found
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

// ConvertAppLinesOnce makes, once after the update that brought lines, every
// table an app adds lines to the lines of its parent table. It runs beside
// the server, never in its way; a run cut short is finished by the next
// start, as each table is converted at most once.
func (a *App) ConvertAppLinesOnce() {
	if !*a.ConfigStore.Config.FeatureFlags.AppBuilder {
		return
	}

	a.runMigration("lines_owned_by_parents", func() error {
		return a.convertAppLines(context.Background(), "")
	})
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
// first start after the update did for the apps it found. The app is saved
// whatever happens, so a failure is only logged.
func (a *App) convertSavedAppLines(ctx context.Context, appID string) {
	if err := a.convertAppLines(ctx, appID); err != nil {
		tlog.Errorw("Failed to make an app's tables lines of their parent", "app_id", appID, "error", err)
	}
}

// convertAppLines converts the tables of one app, or of every app when appID
// is empty, that no conversion has touched yet. A table that is the lines
// of several tables' forms, that an app also fills as a form of its own, or
// that links to its parent through more than one field, is left as it is
// and logged: deleting a parent would delete rows that may not be lines.
func (a *App) convertAppLines(ctx context.Context, appID string) error {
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

		if err := a.convertLinesOnce(ctx, parents[tableID][0]); err != nil {
			return err
		}
	}

	return nil
}

func (a *App) convertLinesOnce(ctx context.Context, p model.AppLinePair) error {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{p.TableID})
	if err != nil {
		return err
	}

	for _, r := range rules {
		if r.TableID == p.TableID && (r.LinesOfTableID != "" || r.ConvertedAt > 0) {
			return nil
		}
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(p.TableID)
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
	c, appErr := a.linesConversionFor(ctx, p.WorkspaceID, p.TableID, model.LinesConvertRequest{LinesOfTableID: p.ParentTableID, LinkField: links[0]}, true)
	if appErr != nil {
		tlog.Warnw("Left a table as it is: its conversion to lines could not be worked out", "table_id", p.TableID, "error", appErr.ID)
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
	differ := slices.ContainsFunc(c.preview.Rules, func(r model.LinesRuleChoice) bool { return len(r.Options) > 1 })
	if c.preview.NoParentCount+c.preview.TwoParentsCount+c.preview.ChangedTotalsCount > 0 || differ {
		log = tlog.Warnw
	}

	log("Made a table the lines of its parent table; its table settings list what to check",
		"table_id", p.TableID, "parent_table_id", p.ParentTableID, "lines", c.preview.Lines, "placed", c.preview.Placed,
		"no_parent", c.preview.NoParentCount, "two_parents", c.preview.TwoParentsCount,
		"changed_totals", c.preview.ChangedTotalsCount, "apps_differ", differ, "took_ms", time.Since(started).Milliseconds())

	return nil
}
