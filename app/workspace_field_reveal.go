// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

// revealingAccess hides, beside the fields a user's roles hide, every field
// whose value would give a hidden one away: a calculation, rollup or lookup
// that reads one, directly or through others, and a value a table rule
// copies, totals or works out from one. Rows, footers, exports, forms, apps
// and project changes all read hidden fields from here, so none of them can
// show such a value.
type revealingAccess struct {
	interfaces.WorkspaceAccess
	a *App

	mu     sync.Mutex
	hidden map[string]map[string]bool
}

// withRevealingFields wraps access when the roles hide any field or may hide
// a table, so users who see everything pay nothing for it.
func (a *App) withRevealingFields(in interfaces.AccessInput, access interfaces.WorkspaceAccess) interfaces.WorkspaceAccess {
	hides := slices.ContainsFunc(in.FieldPerms, func(p model.FieldPermission) bool { return p.Access == model.FieldAccessHidden })
	perTable := slices.ContainsFunc(in.Roles, func(r model.ProjectWorkspaceRole) bool { return r.PerTableMode })
	if !hides && !perTable {
		return access
	}

	return &revealingAccess{WorkspaceAccess: access, a: a, hidden: map[string]map[string]bool{}}
}

func (r *revealingAccess) RestrictedFields(tableID string) map[string]string {
	own := r.WorkspaceAccess.RestrictedFields(tableID)

	r.mu.Lock()
	hidden := r.revealing(tableID)
	r.mu.Unlock()

	if len(hidden) == len(hiddenOnly(own)) {
		return own
	}

	restricted := maps.Clone(own)
	if restricted == nil {
		restricted = map[string]string{}
	}

	for field := range hidden {
		restricted[field] = model.FieldAccessHidden
	}

	return restricted
}

// revealing lists the fields of tableID the user may not see, worked out once
// for each table. Tables whose links lead back to each other are worked out
// together until none of them grows, so that no table keeps a partial answer.
func (r *revealingAccess) revealing(tableID string) map[string]bool {
	if hidden, ok := r.hidden[tableID]; ok || tableID == "" {
		return hidden
	}

	reached := map[string]*revealTable{}
	r.reach(tableID, reached)

	for grew := true; grew; {
		grew = false
		for _, t := range reached {
			if r.grow(t, reached) {
				grew = true
			}
		}
	}

	for id, t := range reached {
		r.hidden[id] = t.hidden
	}

	return r.hidden[tableID]
}

type revealTable struct {
	meta   *model.TableHeaderMeta
	rules  model.TableRules
	hidden map[string]bool
}

// reach loads tableID and every table its calculations and rules read from,
// leaving out the tables already worked out.
func (r *revealingAccess) reach(tableID string, reached map[string]*revealTable) {
	if _, done := r.hidden[tableID]; done || tableID == "" {
		return
	}

	if _, ok := reached[tableID]; ok {
		return
	}

	t := &revealTable{hidden: hiddenOnly(r.WorkspaceAccess.RestrictedFields(tableID))}
	reached[tableID] = t

	ctx, cancel := r.a.dbCtx(context.Background())
	defer cancel()

	meta, err := r.a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil || meta == nil {
		return
	}

	t.meta = meta

	if all, err := r.a.Store.Workspace.GetTableRules(ctx, []string{tableID}); err == nil {
		if i := slices.IndexFunc(all, func(t model.WorkspaceTableRules) bool { return t.TableID == tableID }); i >= 0 {
			t.rules = all[i].Rules
		}
	}

	for _, f := range meta.Fields {
		if f.FieldType != "calculations" || f.Formula == nil {
			continue
		}

		if rollup, ok := f.Formula.Rollup(); ok {
			r.reach(rollup.TableID, reached)
		}
	}

	for _, total := range t.rules.Totals {
		r.reach(total.LinesTableID, reached)
	}

	for _, fetch := range t.rules.FetchFrom {
		r.reach(meta.Links[fetch.LinkField], reached)
	}
}

// grow hides the fields of t that read a field hidden so far, and reports
// whether it hid any.
func (r *revealingAccess) grow(t *revealTable, reached map[string]*revealTable) bool {
	if t.meta == nil {
		return false
	}

	hidden := t.hidden
	hiddenIn := func(tableID, field string) bool {
		if r.tableHidden(tableID) {
			return true
		}

		if h, ok := r.hidden[tableID]; ok {
			return h[field]
		}

		if other, ok := reached[tableID]; ok {
			return other.hidden[field]
		}

		return false
	}

	readsHidden := func(formula any) bool {
		spec, ok := parseAppFormula(formula)
		if !ok {
			return false
		}

		for name := range hidden {
			if referencesField(spec, name) {
				return true
			}
		}

		return false
	}

	reveals := func(f model.WorkspaceFieldData) bool {
		if f.FieldType != "calculations" || f.Formula == nil {
			return false
		}

		if rollup, ok := f.Formula.Rollup(); ok {
			return hidden[rollup.LinkField] || (rollup.Op != "COUNT" && hiddenIn(rollup.TableID, rollup.SourceField))
		}

		return readsHidden(f.Formula)
	}

	grew := false
	hide := func(field string) {
		if !hidden[field] {
			hidden[field] = true
			grew = true
		}
	}

	for name, f := range t.meta.Fields {
		if !hidden[name] && reveals(f) {
			hide(name)
		}
	}

	for _, set := range t.rules.SetFields {
		if readsHidden(set.Formula) {
			hide(set.Field)
		}
	}

	for _, total := range t.rules.Totals {
		if total.Op != "COUNT" && hiddenIn(total.LinesTableID, total.SourceField) {
			hide(total.TargetField)
		}
	}

	for _, fetch := range t.rules.FetchFrom {
		if hidden[fetch.LinkField] || hiddenIn(t.meta.Links[fetch.LinkField], fetch.Col) {
			hide(fetch.Field)
		}
	}

	return grew
}

// tableHidden is whether the roles hide the whole table, so every value read
// from it is hidden too.
func (r *revealingAccess) tableHidden(tableID string) bool {
	return tableID != "" && len(r.VisibleTables([]model.WorkspaceTable{{ID: tableID}})) == 0
}
