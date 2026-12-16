// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const sectionRulesBatch = 500

// MoveSectionRulesOnce moves, once after the update that took them from the
// apps, the totals, numbering, fetched values and names app sections kept
// themselves to their tables, and makes every table an app adds lines to the
// lines of its parent table. It runs beside the server, never in its way.
func (a *App) MoveSectionRulesOnce() {
	if !*a.ConfigStore.Config.FeatureFlags.AppBuilder {
		return
	}

	a.runMigration("app_section_rules_to_tables", func() error {
		return a.moveSectionRules(context.Background(), sectionRulesBatch)
	})
}

// ruleFrom is one app section's version of a rule.
type ruleFrom[T any] struct {
	rule    T
	app     string
	section string
	// fromNumber names the row after the table's number.
	fromNumber bool
}

// tableMove is what the sections of one table's apps say its rules are.
type tableMove struct {
	workspaceID string
	number      []ruleFrom[model.TableAutoNumber]
	fetch       map[string][]ruleFrom[model.TableFetchRule]
	totals      map[string][]ruleFrom[model.TableTotalRule]
	name        []ruleFrom[string]
	conflicts   []leftOut
}

// leftOut is a section's rule the move leaves out, with what shows it.
type leftOut struct {
	model.AppRulesConflict
	text func(n ruleNames) string
}

// ruleNames shows a table's fields by their names.
type ruleNames struct {
	tableID string
	field   func(tableID, field string) string
	target  func(tableID, link string) string
}

// moveSectionRules works the apps' sections out page by page. A rule takes
// effect on its table as it did in the apps: a table that kept its own rules
// before gives its sections its numbering, fetched values and totals, so
// only their names move. A table whose apps differ on a rule, or that has
// one already, keeps its own, and each rule left out is listed with it.
func (a *App) moveSectionRules(ctx context.Context, batch int) error {
	marks, err := a.Store.Workspace.GetLinesMarks(ctx)
	if err != nil {
		return err
	}

	ruled := map[string]bool{}
	for lines, parent := range marks {
		ruled[lines], ruled[parent] = true, true
	}

	moves := map[string]*tableMove{}
	after := ""
	for {
		page, err := a.Store.Workspace.GetSectionRulesPage(ctx, after, batch)
		if err != nil {
			return err
		}

		for _, s := range page {
			addSectionRules(moves, s, ruled[s.TableID])
		}

		if len(page) < batch {
			break
		}

		after = page[len(page)-1].SectionID
	}

	started := time.Now()
	ids := slices.Sorted(maps.Keys(moves))
	for chunk := range slices.Chunk(ids, sectionRulesBatch) {
		if err := a.writeTableMoves(ctx, chunk, moves); err != nil {
			return err
		}
	}

	if err := a.convertAppLines(ctx, "", nil); err != nil {
		return err
	}

	if err := a.dropTotalsOverNoLines(ctx, ids, moves); err != nil {
		return err
	}

	tlog.Infow("Moved the rules of app sections to their tables", "tables", len(ids), "took_ms", time.Since(started).Milliseconds())

	return nil
}

func (m *tableMove) conflict(kind, app, section, reason string, text func(n ruleNames) string) {
	m.conflicts = append(m.conflicts, leftOut{model.AppRulesConflict{Kind: kind, App: app, Section: section, Reason: reason}, text})
}

// addSectionRules notes the rules of one section that took effect, on the
// table it adds rows to.
func addSectionRules(moves map[string]*tableMove, s model.AppSectionRules, ruled bool) {
	if s.SectionType != "form" && s.SectionType != "repeating" {
		return
	}

	m := moves[s.TableID]
	if m == nil {
		m = &tableMove{workspaceID: s.WorkspaceID, fetch: map[string][]ruleFrom[model.TableFetchRule]{}, totals: map[string][]ruleFrom[model.TableTotalRule]{}}
	}

	form := s.SectionType == "form"
	numbered := form && s.AutoNumber != nil && !model.IsServerKeptColumn(s.AutoNumber.Field)
	if !ruled && numbered {
		m.number = append(m.number, ruleFrom[model.TableAutoNumber]{rule: *s.AutoNumber, app: s.AppName, section: s.SectionName})
	}

	for _, f := range s.FetchFrom {
		if !ruled && !model.IsServerKeptColumn(f.Field) {
			m.fetch[f.Field] = append(m.fetch[f.Field], ruleFrom[model.TableFetchRule]{rule: f, app: s.AppName, section: s.SectionName})
		}
	}

	for _, t := range s.Totals {
		if ruled || !form || model.IsServerKeptColumn(t.TargetField) {
			continue
		}

		rule := model.TableTotalRule{TargetField: t.TargetField, LinesTableID: t.SourceTableID, SourceField: t.SourceField, Op: t.Op}
		if !slices.Contains(tableTotalOps, rule.Op) {
			rule.Op = "SUM"
		}

		if t.SourceType != "repeating" || t.SourceTableID == "" || t.SourceTableID == s.TableID {
			m.conflict("totals", s.AppName, s.SectionName, model.AppRulesNotLines, func(n ruleNames) string { return totalText(n, rule) })
			continue
		}

		m.totals[rule.TargetField] = append(m.totals[rule.TargetField], ruleFrom[model.TableTotalRule]{rule: rule, app: s.AppName, section: s.SectionName})
	}

	if s.NameFillSectionID == s.SectionID && s.NameFillField != "" {
		m.name = append(m.name, ruleFrom[string]{rule: s.NameFillField, app: s.AppName, section: s.SectionName})
		moves[s.TableID] = m

		return
	}

	if s.NameFillSectionID != "" && s.NameFillField != "" {
		m.conflict("name_from", s.AppName, s.SectionName, model.AppRulesOtherSection, func(n ruleNames) string {
			return n.field(s.NameFillTableID, s.NameFillField)
		})
	}

	if form && (ruled || numbered) {
		m.name = append(m.name, ruleFrom[string]{app: s.AppName, section: s.SectionName, fromNumber: true})
	}

	moves[s.TableID] = m
}

// pickRule gives the rule a table keeps of one kind: its own, or the one
// version its apps have. It lists each section whose version is left out.
func pickRule[T any](m *tableMove, kind string, own *T, from []ruleFrom[T], text func(ruleNames, T) string) *T {
	same := func(x, y T) bool {
		a, _ := json.Marshal(x)
		b, _ := json.Marshal(y)
		return string(a) == string(b)
	}

	if own != nil {
		for _, f := range from {
			if !same(f.rule, *own) {
				m.conflict(kind, f.app, f.section, model.AppRulesTableKept, func(n ruleNames) string { return text(n, f.rule) })
			}
		}

		return own
	}

	if len(from) == 0 {
		return nil
	}

	if slices.ContainsFunc(from[1:], func(f ruleFrom[T]) bool { return !same(f.rule, from[0].rule) }) {
		for _, f := range from {
			m.conflict(kind, f.app, f.section, model.AppRulesDiffer, func(n ruleNames) string { return text(n, f.rule) })
		}

		return nil
	}

	return &from[0].rule
}

func totalText(n ruleNames, t model.TableTotalRule) string {
	return fmt.Sprintf("%s = %s(%s)", n.field(n.tableID, t.TargetField), t.Op, n.field(t.LinesTableID, t.SourceField))
}

// writeTableMoves writes the rules the apps' sections give a chunk of tables.
func (a *App) writeTableMoves(ctx context.Context, tableIDs []string, moves map[string]*tableMove) error {
	all, err := a.Store.Workspace.GetTableRules(ctx, tableIDs)
	if err != nil {
		return err
	}

	names := map[string]func(tableID, field string) string{}
	for _, tableID := range tableIDs {
		m := moves[tableID]
		rules := model.WorkspaceTableRules{TableID: tableID, WorkspaceID: m.workspaceID}
		if i := slices.IndexFunc(all, func(r model.WorkspaceTableRules) bool { return r.TableID == tableID }); i >= 0 {
			rules = all[i]
		}

		before, _ := json.Marshal(rules.Rules)
		moveRules(m, &rules.Rules)
		after, _ := json.Marshal(rules.Rules)
		if string(before) == string(after) && len(m.conflicts) == 0 {
			continue
		}

		if names[m.workspaceID] == nil {
			names[m.workspaceID] = a.fieldNames(ctx, m.workspaceID)
		}

		n := ruleNames{tableID: tableID, field: names[m.workspaceID], target: a.linkTarget}
		rules.Rules.FromApps = &model.AppRulesMove{MovedAt: time.Now().Unix()}
		for _, c := range m.conflicts {
			c.Summary = c.text(n)
			rules.Rules.FromApps.Conflicts = append(rules.Rules.FromApps.Conflicts, c.AppRulesConflict)
		}

		if err := a.Store.Workspace.SaveTableRules(ctx, rules); err != nil {
			return err
		}

		a.indexAutoNumber(ctx, tableID, rules.Rules)
		if len(m.conflicts) > 0 {
			tlog.Warnw("Moved the rules of app sections to their table, leaving some out; its table settings list them",
				"table_id", tableID, "left_out", len(m.conflicts))
		}
	}

	return nil
}

// moveRules gives the table the rules its apps' sections had, kind by kind.
func moveRules(m *tableMove, r *model.TableRules) {
	r.AutoNumber = pickRule(m, "auto_number", r.AutoNumber, m.number, func(n ruleNames, x model.TableAutoNumber) string {
		return fmt.Sprintf("%s: %s%0*d", n.field(n.tableID, x.Field), x.Prefix, x.Padding, 1)
	})

	for _, field := range slices.Sorted(maps.Keys(m.fetch)) {
		i := slices.IndexFunc(r.FetchFrom, func(f model.TableFetchRule) bool { return f.Field == field })
		var own *model.TableFetchRule
		if i >= 0 {
			own = &r.FetchFrom[i]
		}

		picked := pickRule(m, "fetch_from", own, m.fetch[field], func(n ruleNames, f model.TableFetchRule) string {
			target := n.target(n.tableID, f.LinkField)
			return fmt.Sprintf("%s ← %s › %s", n.field(n.tableID, f.Field), n.field(n.tableID, f.LinkField), n.field(target, f.Col))
		})
		if own == nil && picked != nil {
			r.FetchFrom = append(r.FetchFrom, *picked)
		}
	}

	for _, field := range slices.Sorted(maps.Keys(m.totals)) {
		i := slices.IndexFunc(r.Totals, func(t model.TableTotalRule) bool { return t.TargetField == field })
		var own *model.TableTotalRule
		if i >= 0 {
			own = &r.Totals[i]
		}

		picked := pickRule(m, "totals", own, m.totals[field], totalText)
		if own == nil && picked != nil {
			r.Totals = append(r.Totals, *picked)
		}
	}

	names := make([]ruleFrom[string], 0, len(m.name))
	for _, n := range m.name {
		if n.fromNumber && r.AutoNumber != nil {
			n.rule = r.AutoNumber.Field
		}

		if n.rule != "" {
			names = append(names, n)
		}
	}

	var own *string
	if r.NameFrom != nil {
		own = &r.NameFrom.Field
	}

	nameText := func(n ruleNames, f string) string { return n.field(n.tableID, f) }
	if picked := pickRule(m, "name_from", own, names, nameText); picked != nil && own == nil {
		r.NameFrom = &model.TableNameFrom{Field: *picked}
	}
}

// dropTotalsOverNoLines takes out the totals moved to a table over rows that
// could not be made its lines, and lists them.
func (a *App) dropTotalsOverNoLines(ctx context.Context, tableIDs []string, moves map[string]*tableMove) error {
	marks, err := a.Store.Workspace.GetLinesMarks(ctx)
	if err != nil {
		return err
	}

	for chunk := range slices.Chunk(tableIDs, sectionRulesBatch) {
		all, err := a.Store.Workspace.GetTableRules(ctx, chunk)
		if err != nil {
			return err
		}

		for _, r := range all {
			if !slices.Contains(chunk, r.TableID) || len(moves[r.TableID].totals) == 0 || r.Rules.FromApps == nil {
				continue
			}

			kept := slices.DeleteFunc(slices.Clone(r.Rules.Totals), func(t model.TableTotalRule) bool {
				if marks[t.LinesTableID] == r.TableID {
					return false
				}

				n := ruleNames{tableID: r.TableID, field: a.fieldNames(ctx, r.WorkspaceID)}
				for _, from := range moves[r.TableID].totals[t.TargetField] {
					if from.rule == t {
						r.Rules.FromApps.Conflicts = append(r.Rules.FromApps.Conflicts, model.AppRulesConflict{
							Kind: "totals", App: from.app, Section: from.section, Summary: totalText(n, t), Reason: model.AppRulesNotLines,
						})
					}
				}

				return true
			})
			if len(kept) == len(r.Rules.Totals) {
				continue
			}

			r.Rules.Totals = kept
			if err := a.Store.Workspace.SaveTableRules(ctx, r); err != nil {
				return err
			}

			tlog.Warnw("Left out totals moved from apps: their rows could not be made lines of the table", "table_id", r.TableID)
		}
	}

	return nil
}

// linkTarget is the table a link field of the table picks from; "" when it
// is not a link.
func (a *App) linkTarget(tableID, link string) string {
	meta, err := a.Store.Workspace.GetTableHeaderMeta(context.Background(), tableID)
	if err != nil {
		return ""
	}

	return meta.LinkedTables[meta.Links[link]].ParentTableID
}
