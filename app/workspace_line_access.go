// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"sync"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

// lineParentAccess shows a line only where its parent shows: a table marked
// as the lines of another gets, beside its own row scopes, the rows of the
// parent the user may see. A line with no parent follows its own table's
// scopes alone, and a parent every row of which shows changes nothing.
type lineParentAccess struct {
	interfaces.WorkspaceAccess
	a *App

	mu      sync.Mutex
	parents map[string]model.WorkspaceTableRules
}

func (a *App) withLineParents(access interfaces.WorkspaceAccess) interfaces.WorkspaceAccess {
	return &lineParentAccess{WorkspaceAccess: access, a: a, parents: map[string]model.WorkspaceTableRules{}}
}

func (l *lineParentAccess) RowScopes(tableID string) []model.RowScope {
	own := l.WorkspaceAccess.RowScopes(tableID)

	rules := l.parentOf(tableID)
	if rules.LinesOfTableID == "" || l.loops(tableID) || len(l.RowScopes(rules.LinesOfTableID)) == 0 {
		return own
	}

	if len(own) == 0 {
		return []model.RowScope{{LinesOf: rules.LinesOfTableID, LinesLink: rules.LinesLinkField}}
	}

	scopes := slices.Clone(own)
	for i := range scopes {
		scopes[i].LinesOf, scopes[i].LinesLink = rules.LinesOfTableID, rules.LinesLinkField
	}

	return scopes
}

// parentOf is the rules marking tableID as lines, read once per table; empty
// when it is not marked or they cannot be read.
func (l *lineParentAccess) parentOf(tableID string) model.WorkspaceTableRules {
	l.mu.Lock()
	defer l.mu.Unlock()

	if rules, ok := l.parents[tableID]; ok {
		return rules
	}

	var found model.WorkspaceTableRules
	rules, err := l.a.Store.Workspace.GetTableRules(context.Background(), []string{tableID})
	if err == nil {
		for _, r := range rules {
			if r.TableID == tableID && r.LinesLinkField != "" {
				found = r
			}
		}
	}

	l.parents[tableID] = found

	return found
}

// loops reports whether following the parents up from tableID comes back to
// it, which marks no table as lines for good.
func (l *lineParentAccess) loops(tableID string) bool {
	seen := map[string]bool{}
	for t := l.parentOf(tableID).LinesOfTableID; t != ""; t = l.parentOf(t).LinesOfTableID {
		if t == tableID || seen[t] {
			return true
		}

		seen[t] = true
	}

	return false
}

// lineParentFilter keeps the lines of linesTableID with no parent the user
// may not see in parentTableID, through the lines' link field.
func (a *App) lineParentFilter(access interfaces.WorkspaceAccess, userID, linesTableID, parentTableID, linkField string) model.SQLFilter {
	noMatch := model.SQLFilter{SQL: "1 = 0"}

	parentScope := a.rowScopeFilter(access, userID, parentTableID)
	if parentScope.SQL == "" {
		return model.SQLFilter{}
	}

	linesName, err := a.Store.Workspace.GetTableName(linesTableID)
	if err != nil {
		return noMatch
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(linesName)
	if err != nil {
		return noMatch
	}

	headers := a.buildTableHeaders(linesTableID, colTypes, false, true)
	i := slices.IndexFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == linkField && h.LinkedID != "" })
	if i < 0 {
		return noMatch
	}

	link := headers[i]
	junction, err := a.Store.Workspace.GetTableName(link.LinkedID)
	if err != nil || !safeTableName.MatchString(junction) {
		return noMatch
	}

	parentName, err := a.Store.Workspace.GetTableName(parentTableID)
	if err != nil || !safeTableName.MatchString(parentName) {
		return noMatch
	}

	// The parent's scope is written against main, so it reads the parent
	// row under that name, inside the line's own query.
	unseen := func(parentID string) string {
		return "NOT EXISTS (SELECT 1 FROM `" + parentName + "` AS main WHERE main.id = " + parentID + " AND (" + parentScope.SQL + "))"
	}

	outside := "line_parent.table_item_id = main.id AND " + unseen("line_parent.parent_table_item_id")
	args := slices.Clone(parentScope.Args)
	if link.LinkBothDirections {
		outside = "(" + outside + ") OR (line_parent.parent_table_item_id = main.id AND " + unseen("line_parent.table_item_id") + ")"
		args = append(args, parentScope.Args...)
	}

	return model.SQLFilter{SQL: "NOT EXISTS (SELECT 1 FROM `" + junction + "` AS line_parent WHERE " + outside + ")", Args: args}
}
