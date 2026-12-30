// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/twigex/twigex/model"
)

// gridRows gives each row the user's grid shows, by id.
func (s *realtimeScene) gridRows(user model.User, tableID string) map[string]map[string]any {
	s.t.Helper()

	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, tableID, "", model.FilterPayload{Limit: 500}, user, false)
	if appErr != nil {
		s.t.Fatalf("grid of %s for %s: %v", tableID, user.Username, appErr)
	}

	rows := map[string]map[string]any{}
	for _, row := range table.DataBase {
		rows[fmt.Sprint(row["id"])] = row
	}

	return rows
}

func TestATaskOpenedByIDShowsTheRollupsAndLookupsTheGridShows(t *testing.T) {
	s := newCustomersScene(t)
	notes := s.table("Notes")
	line := s.field(notes, "link", s.lines, "Line", nil)
	qty := s.field(notes, "calculations", "", "Qty", rollupOver(s.lines, line, s.qty, "LOOKUP"))
	for i, lineID := range s.lineIDs {
		note := s.task(notes, fmt.Sprintf("Note %d", i+1))
		if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, notes, note, line, []string{lineID}, nil, s.boss, false); appErr != nil {
			t.Fatalf("link %s to its line: %v", note, appErr)
		}
	}

	fields := map[string][]string{
		s.orders:    {s.count, s.tenfold, s.priced, s.perLine},
		s.customers: {s.spend},
		notes:       {qty},
	}

	for _, user := range []model.User{s.boss, s.clerk} {
		for tableID, names := range fields {
			for id, row := range s.gridRows(user, tableID) {
				item, _, appErr := s.a.GetItemForTableByID(context.Background(), s.ws, tableID, id, user)
				if appErr != nil {
					t.Fatalf("%s opens %s: %v", user.Username, row["name"], appErr)
				}

				for _, name := range names {
					if got, want := fmt.Sprint(item[name]), fmt.Sprint(row[name]); got != want {
						t.Errorf("%s opens %s: %s = %s, the grid shows %s", user.Username, row["name"], name, got, want)
					}
				}
			}
		}
	}

	s.heard(s.clerk)
	for tableID, names := range fields {
		for id, row := range s.gridRows(s.clerk, tableID) {
			s.set(s.boss, tableID, id, "name", fmt.Sprint(row["name"], " renamed"))

			sent := false
			for _, change := range s.heard(s.clerk) {
				task, _ := change["task"].(map[string]any)
				if fmt.Sprint(task["id"]) != id {
					continue
				}

				sent = true
				for _, name := range names {
					if got, want := fmt.Sprint(task[name]), fmt.Sprint(row[name]); got != want {
						t.Errorf("the clerk is sent %s with %s = %s, the grid shows %s", row["name"], name, got, want)
					}
				}
			}

			if !sent {
				t.Errorf("the clerk was not sent the change of %s", row["name"])
			}
		}
	}
}

// The clerk sees none of the second and third orders' lines, so their counts,
// and the second customer's spend, are 0 for the clerk, where the database
// stores what every line gives.
func TestEveryOtherReadOfARowShowsTheRollupsTheMembersGridShows(t *testing.T) {
	s := newCustomersScene(t)
	ctx := context.Background()
	if _, err := s.db.Exec("UPDATE workspace_roles SET permissions = CONCAT(permissions, ' ', ?, ' ', ?) WHERE workspace_id = ? AND name = 'clerk'", model.PermissionViewGrid, model.PermissionViewKanban, s.ws); err != nil {
		t.Fatalf("clerk opens apps: %v", err)
	}

	order, customerID := s.orderIDs[1], s.customerIDs[1]
	orders, customers := s.gridRows(s.clerk, s.orders), s.gridRows(s.clerk, s.customers)

	check := func(path string, row map[string]any, want map[string]any, fields ...string) {
		t.Helper()

		if row == nil {
			t.Errorf("%s: no row", path)
			return
		}

		for _, f := range fields {
			if got, want := fmt.Sprint(row[f]), fmt.Sprint(want[f]); got != want {
				t.Errorf("%s: %s = %s, the clerk's grid shows %s", path, f, got, want)
			}
		}
	}

	updated, appErr := s.a.UpdateWorkspaceTask(ctx, s.ws, s.orders, order, "name", "Order 2", s.clerk, "", false)
	if appErr != nil {
		t.Fatalf("update: %v", appErr)
	}

	check("the update's answer", *updated, orders[order], s.count, s.tenfold)

	board, appErr := s.a.CreateView(ctx, s.ws, s.orders, "", "Board", "kanban", true, s.boss, "status", "")
	if appErr != nil {
		t.Fatalf("board: %v", appErr)
	}

	page, appErr := s.a.GetKanbanData(ctx, s.ws, s.orders, board.ID, "", "", 50, model.FilterPayload{}, s.clerk)
	if appErr != nil {
		t.Fatalf("kanban: %v", appErr)
	}

	var card map[string]any
	for _, column := range page.Columns {
		for _, task := range column.Tasks {
			if fmt.Sprint(task["id"]) == order {
				card = task
			}
		}
	}

	check("the kanban card", card, orders[order], s.count, s.tenfold)

	subs := []model.WorkspaceFormSubmission{{TaskID: customerID}}
	if err := s.a.attachSubmissionRows(ctx, subs, s.ws, s.customers, s.clerk); err != nil {
		t.Fatalf("submission rows: %v", err)
	}

	check("the form submission's row", subs[0].Row, customers[customerID], s.spend)

	fetched, appErr := s.a.appFetchedValue(ctx, s.clerk, s.ws, s.orders, order, s.tenfold)
	if appErr != nil {
		t.Fatalf("fetch: %v", appErr)
	}

	check("the app's fetched value", map[string]any{s.tenfold: fetched}, orders[order], s.tenfold)

	picks := s.table("Picks")
	pick := s.field(picks, "link", s.orders, "Order", nil)
	looked := s.field(picks, "calculations", "", "Looked up", rollupOver(s.orders, pick, s.tenfold, "LOOKUP"))
	pickField := s.appField(picks, pick, "link")
	pickField.ParentTableID = s.orders
	list := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.orders, Name: "Orders", SectionType: "list",
		Fields: []model.WorkspaceAppSectionField{s.appField(s.orders, "name", "text"), s.appField(s.orders, s.tenfold, "calculations")}}
	form := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: picks, Name: "Pick", SectionType: "form", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{
			s.appField(picks, "name", "text"), pickField,
			s.appField(picks, looked, "calculations"),
		}}
	customer := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.customers, Name: "Customer", SectionType: "form",
		Fields: []model.WorkspaceAppSectionField{s.appField(s.customers, "name", "text")}}

	app, appErr := s.a.CreateWorkspaceApp(ctx, s.ws, model.WorkspaceApp{Name: "Orders", Sections: []model.WorkspaceAppSection{list, form, customer}}, s.boss)
	if appErr != nil {
		t.Fatalf("app: %v", appErr)
	}

	for _, sec := range app.Sections {
		switch sec.Name {
		case list.Name:
			list = sec
		case customer.Name:
			customer = sec
		}
	}

	listed, appErr := s.a.GetPublicAppListSection(ctx, app.PublicToken, list.ID, &s.clerk, 1, 50, "")
	if appErr != nil {
		t.Fatalf("app list: %v", appErr)
	}

	for _, row := range listed.Rows {
		if fmt.Sprint(row["id"]) == order {
			check("the app's list", row, orders[order], s.tenfold)
		}
	}

	picked, appErr := s.a.GetPublicAppLinkedItems(ctx, app.PublicToken, s.orders, &s.clerk, "", 1, 50)
	if appErr != nil {
		t.Fatalf("app picker: %v", appErr)
	}

	for _, item := range picked.Items {
		if fmt.Sprint(item["id"]) == order {
			check("the app's picker", item, orders[order], s.tenfold)
		}
	}

	reader := s.a.newAppSessionReader(s.clerk, app, func(model.WorkspaceAppSection) model.SQLFilter { return model.SQLFilter{} }, nil, nil)
	check("the app's session row", reader.sectionRows(ctx, customer, []string{customerID})[customerID], customers[customerID], s.spend)
}
