// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type revealStore struct {
	fakeAccessWorkspaceStore
	meta  map[string]*model.TableHeaderMeta
	rules map[string]model.TableRules
}

func (s *revealStore) GetTableHeaderMeta(_ context.Context, tableID string) (*model.TableHeaderMeta, error) {
	return s.meta[tableID], nil
}

func (s *revealStore) GetTableRules(_ context.Context, tableIDs []string) ([]model.WorkspaceTableRules, error) {
	var out []model.WorkspaceTableRules
	for _, id := range tableIDs {
		out = append(out, model.WorkspaceTableRules{TableID: id, Rules: s.rules[id]})
	}

	return out, nil
}

type tableHiddenAccess struct {
	openAccess
	hidden map[string]map[string]string
}

func (h tableHiddenAccess) RestrictedFields(tableID string) map[string]string {
	return h.hidden[tableID]
}

func TestAValueReadInACycleOfTablesIsHiddenWhicheverTableIsAskedFirst(t *testing.T) {
	s := &revealStore{
		meta: map[string]*model.TableHeaderMeta{
			"orders": {Fields: map[string]model.WorkspaceFieldData{"net": {}}},
			"lines": {
				Fields: map[string]model.WorkspaceFieldData{
					"amount":    {FieldType: "calculations", Formula: expression("[qty] * [price]")},
					"order_net": {},
				},
				Links: map[string]string{"order": "orders"},
			},
		},
		rules: map[string]model.TableRules{
			"orders": {Totals: []model.TableTotalRule{{TargetField: "net", LinesTableID: "lines", SourceField: "amount", Op: "SUM"}}},
			"lines":  {FetchFrom: []model.TableFetchRule{{Field: "order_net", LinkField: "order", Col: "net"}}},
		},
	}

	a := &App{ConfigStore: config.ConfigStore{Config: &model.ServerConfig{SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)}}}}
	a.Store.Workspace = s

	want := map[string][]string{"lines": {"price", "amount", "order_net"}, "orders": {"net"}}

	for _, first := range []string{"orders", "lines"} {
		access := a.withRevealingFields(
			interfaces.AccessInput{FieldPerms: []model.FieldPermission{{Access: model.FieldAccessHidden}}},
			tableHiddenAccess{hidden: map[string]map[string]string{"lines": {"price": model.FieldAccessHidden}}},
		)

		access.RestrictedFields(first)

		for table, fields := range want {
			restricted := access.RestrictedFields(table)
			for _, field := range fields {
				if restricted[field] != model.FieldAccessHidden {
					t.Errorf("asking %s first: %s.%s is not hidden", first, table, field)
				}
			}
		}
	}
}

type tableGoneAccess struct {
	openAccess
	gone string
}

func (g tableGoneAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	return slices.DeleteFunc(slices.Clone(tables), func(t model.WorkspaceTable) bool { return t.ID == g.gone })
}

func TestAValueCopiedOrTotalledFromAHiddenTableIsHidden(t *testing.T) {
	s := &revealStore{
		meta: map[string]*model.TableHeaderMeta{
			"customers": {Fields: map[string]model.WorkspaceFieldData{"credit": {}}},
			"lines":     {Fields: map[string]model.WorkspaceFieldData{"amount": {}}},
			"orders": {
				Fields: map[string]model.WorkspaceFieldData{"credit": {}, "net": {}, "note": {}},
				Links:  map[string]string{"customer": "customers"},
			},
		},
		rules: map[string]model.TableRules{
			"orders": {
				FetchFrom: []model.TableFetchRule{{Field: "credit", LinkField: "customer", Col: "credit"}},
				Totals:    []model.TableTotalRule{{TargetField: "net", LinesTableID: "lines", SourceField: "amount", Op: "SUM"}},
			},
		},
	}

	a := &App{ConfigStore: config.ConfigStore{Config: &model.ServerConfig{SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)}}}}
	a.Store.Workspace = s

	for _, gone := range []string{"customers", "lines"} {
		access := a.withRevealingFields(
			interfaces.AccessInput{Roles: []model.ProjectWorkspaceRole{{PerTableMode: true}}},
			tableGoneAccess{gone: gone},
		)

		restricted := access.RestrictedFields("orders")
		want := map[string]string{"customers": "credit", "lines": "net"}[gone]
		if restricted[want] != model.FieldAccessHidden || restricted["note"] != "" {
			t.Errorf("%s hidden: orders' restricted fields %v, want %s hidden and note open", gone, restricted, want)
		}
	}
}
