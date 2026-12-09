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

// withRevealingFields wraps access when the roles hide any field at all, so
// users who see every field pay nothing for it.
func (a *App) withRevealingFields(in interfaces.AccessInput, access interfaces.WorkspaceAccess) interfaces.WorkspaceAccess {
	hides := slices.ContainsFunc(in.FieldPerms, func(p model.FieldPermission) bool { return p.Access == model.FieldAccessHidden })
	if !hides {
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
// for each table. A table found again while it is being worked out, through
// links that lead back to it, answers with what is known so far.
func (r *revealingAccess) revealing(tableID string) map[string]bool {
	if hidden, ok := r.hidden[tableID]; ok || tableID == "" {
		return hidden
	}

	hidden := hiddenOnly(r.WorkspaceAccess.RestrictedFields(tableID))
	r.hidden[tableID] = hidden

	ctx, cancel := r.a.dbCtx(context.Background())
	defer cancel()

	meta, err := r.a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil || meta == nil {
		return hidden
	}

	var rules model.TableRules
	if all, err := r.a.Store.Workspace.GetTableRules(ctx, []string{tableID}); err == nil {
		if i := slices.IndexFunc(all, func(t model.WorkspaceTableRules) bool { return t.TableID == tableID }); i >= 0 {
			rules = all[i].Rules
		}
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
			return hidden[rollup.LinkField] || (rollup.Op != "COUNT" && r.revealing(rollup.TableID)[rollup.SourceField])
		}

		return readsHidden(f.Formula)
	}

	for grew := true; grew; {
		grew = false
		hide := func(field string) {
			if !hidden[field] {
				hidden[field] = true
				grew = true
			}
		}

		for name, f := range meta.Fields {
			if !hidden[name] && reveals(f) {
				hide(name)
			}
		}

		for _, set := range rules.SetFields {
			if readsHidden(set.Formula) {
				hide(set.Field)
			}
		}

		for _, total := range rules.Totals {
			if total.Op != "COUNT" && r.revealing(total.LinesTableID)[total.SourceField] {
				hide(total.TargetField)
			}
		}

		for _, fetch := range rules.FetchFrom {
			if hidden[fetch.LinkField] || r.revealing(meta.Links[fetch.LinkField])[fetch.Col] {
				hide(fetch.Field)
			}
		}
	}

	return hidden
}
