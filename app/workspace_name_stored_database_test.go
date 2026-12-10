// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

// newNamedOrdersScene makes three orders whose label joins the order's Name
// with its customer, and whose customers sort the other way round.
func newNamedOrdersScene(t *testing.T) (*realtimeScene, string) {
	t.Helper()

	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.Store.Workspace.SetDocumentRules(documentRules{a})

	s := &realtimeScene{t: t, a: a, db: database}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)
	workspace, appErr := a.CreateProjectWorkspace(s.boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	s.ws = workspace.ID
	s.orders = s.table("Orders")
	customer := s.field(s.orders, "text", "", "Customer", nil)
	label := s.field(s.orders, "calculations", "", "Label", &model.FormulaSpec{Name: "JOIN", Args: []model.FormulaArg{
		{Type: "const", Value: " / "}, {Type: "field", Value: "name"}, {Type: "field", Value: customer},
	}})

	for i, name := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		id := s.task(s.orders, name)
		s.orderIDs = append(s.orderIDs, id)
		s.set(s.boss, s.orders, id, customer, []string{"Cy", "Bob", "Ann"}[i])
	}

	return s, label
}

func TestACalculationOverTheNameIsStoredForFiltersAndSorts(t *testing.T) {
	s, label := newNamedOrdersScene(t)

	found := s.orderNames(s.boss, model.FilterPayload{FlatFilters: []model.Filter{{Field: label, Operator: "is", Value: "ORD-2 / Bob"}}})
	if !slices.Equal(found, []string{"ORD-2"}) {
		t.Errorf("label is ORD-2 / Bob: %v, want ORD-2", found)
	}

	sorted := s.orderNames(s.boss, model.FilterPayload{Sort: []model.SortParam{{Field: label, Direction: "asc"}}})
	if !slices.Equal(sorted, []string{"ORD-1", "ORD-2", "ORD-3"}) {
		t.Errorf("sorted by label: %v, want by the Name it starts with", sorted)
	}

	s.set(s.boss, s.orders, s.orderIDs[1], "name", "ORD-9")
	found = s.orderNames(s.boss, model.FilterPayload{FlatFilters: []model.Filter{{Field: label, Operator: "starts_with", Value: "ORD-9 /"}}})
	if !slices.Equal(found, []string{"ORD-9"}) {
		t.Errorf("label after a rename: %v, want ORD-9", found)
	}
}

func TestACalculationOverTheNameStoredWithoutItIsFilledAtStart(t *testing.T) {
	s, label := newNamedOrdersScene(t)

	var table string
	if err := s.db.QueryRow("SELECT name FROM workspace_tables WHERE id = ?", s.orders).Scan(&table); err != nil {
		t.Fatal(err)
	}

	if _, err := s.db.Exec("UPDATE `"+table+"` SET `"+label+"` = 'Bob' WHERE id = ?", s.orderIDs[1]); err != nil {
		t.Fatal(err)
	}

	if err := s.a.storeRowFormulas(context.Background()); err != nil {
		t.Fatal(err)
	}

	found := s.orderNames(s.boss, model.FilterPayload{FlatFilters: []model.Filter{{Field: label, Operator: "is", Value: "ORD-2 / Bob"}}})
	if !slices.Equal(found, []string{"ORD-2"}) {
		t.Errorf("label is ORD-2 / Bob after the fill: %v, want ORD-2", found)
	}
}
