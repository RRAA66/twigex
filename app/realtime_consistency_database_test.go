// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

// These tests keep three users connected to a real database in
// TEST_MYSQL_DSN while the tables change: boss sees everything, clerk has a
// role that hides the lines' price and shows only the lines of the first
// order, and viewer watches the orders. After every change, each user's grid
// as the changes they heard left it must be what a reload shows them.

// limitedRoles hides what the clerk role's field permissions hide and shows
// the clerk only the lines whose order is one of orders.
type limitedRoles struct {
	linesTable string
	orderField string
	orders     []string
	hideTable  string
	granted    []string // when set, the only tables the clerk sees, as a per-table role grants them
}

func (r *limitedRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	if !slices.ContainsFunc(in.Roles, func(role model.ProjectWorkspaceRole) bool { return role.Name == "clerk" }) {
		return openAccess{}
	}

	hidden := map[string]map[string]string{}
	for _, p := range in.FieldPerms {
		if hidden[p.TableID] == nil {
			hidden[p.TableID] = map[string]string{}
		}

		hidden[p.TableID][p.FieldName] = p.Access
	}

	return clerkAccess{roles: r, hidden: hidden}
}

type clerkAccess struct {
	openAccess
	roles  *limitedRoles
	hidden map[string]map[string]string
}

func (c clerkAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	return slices.DeleteFunc(slices.Clone(tables), func(t model.WorkspaceTable) bool {
		return c.roles.hideTable != "" && t.ID == c.roles.hideTable || c.roles.granted != nil && !slices.Contains(c.roles.granted, t.ID)
	})
}

func (c clerkAccess) RestrictedFields(tableID string) map[string]string { return c.hidden[tableID] }

func (c clerkAccess) RowScopes(tableID string) []model.RowScope {
	if tableID != c.roles.linesTable {
		return nil
	}

	return []model.RowScope{{Conditions: []model.RowCondition{{Field: c.roles.orderField, RecordIDs: c.roles.orders}}}}
}

type realtimeScene struct {
	t           *testing.T
	a           *App
	db          *sql.DB
	ws          string
	boss        model.User
	clerk       model.User
	viewer      model.User
	clients     map[string]*Client
	orders      string
	lines       string
	order       string // the lines' link to their order
	price       string
	qty         string
	amount      string // qty * price
	doubled     string // amount * 2, through another calculation
	net         string // the order's total of its lines' amounts
	priced      string // the order's rollup of its lines' prices
	count       string // the order's rollup counting its lines
	perLine     string // prices / count, a calculation over rollups
	tenfold     string // count * 10, a calculation over a rollup the clerk sees
	products    string
	productLink string
	listPrice   string
	shown       map[string][]string // the fields compared, by table
	orderIDs    []string
	lineIDs     []string
}

// newRealtimeScene makes orders with their lines; withRollups adds the
// orders' rollups of their lines, which send the orders again on their own
// whenever a line changes.
func newRealtimeScene(t *testing.T, orders, linesPerOrder int, withRollups bool) *realtimeScene {
	t.Helper()

	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.rollupsStored.Store(true)
	a.Store.Auth = countingAuth{}
	a.Store.Workspace.SetDocumentRules(documentRules{a})
	a.Server.License = &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{WorkspaceRoles: boolPtr(true), Forms: boolPtr(true)},
	}
	ctx := context.Background()

	s := &realtimeScene{t: t, a: a, db: database}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)
	s.clerk = createRealUser(t, a, "clerk", model.SystemUserRoleId)
	s.viewer = createRealUser(t, a, "viewer", model.SystemUserRoleId)

	workspace, appErr := a.CreateProjectWorkspace(s.boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	s.ws = workspace.ID
	s.orders = s.table("Orders")
	s.lines = s.table("Lines")

	s.order = s.field(s.lines, "link", s.orders, "Order", nil)
	s.qty = s.field(s.lines, "number", "", "Qty", nil)
	s.price = s.field(s.lines, "decimal", "", "Price", nil)
	s.amount = s.field(s.lines, "calculations", "", "Amount", &model.FormulaSpec{Type: "expression", Source: "[" + s.qty + "] * [" + s.price + "]"})
	s.doubled = s.field(s.lines, "calculations", "", "Doubled", &model.FormulaSpec{Type: "expression", Source: "[" + s.amount + "] * 2"})

	_, appErr = a.ConvertLines(ctx, s.ws, s.lines, model.LinesConvertRequest{LinesOfTableID: s.orders, LinkField: s.order}, s.boss)
	if appErr != nil {
		t.Fatalf("mark lines: %v", appErr)
	}

	s.net = s.field(s.orders, "decimal", "", "Net", nil)
	_, appErr = a.SaveTableRules(ctx, s.ws, s.orders, model.TableRules{Totals: []model.TableTotalRule{
		{TargetField: s.net, LinesTableID: s.lines, SourceField: s.amount, Op: "SUM"},
	}}, s.boss)
	if appErr != nil {
		t.Fatalf("totals: %v", appErr)
	}

	if withRollups {
		backLink := s.linkBack(s.orders, s.lines)
		s.priced = s.field(s.orders, "calculations", "", "Prices", rollupOver(s.lines, backLink, s.price, "SUM"))
		s.count = s.field(s.orders, "calculations", "", "Lines", rollupOver(s.lines, backLink, "", "COUNT"))
		s.perLine = s.field(s.orders, "calculations", "", "Per line", &model.FormulaSpec{Type: "expression", Source: "[" + s.priced + "] / [" + s.count + "]"})
		s.tenfold = s.field(s.orders, "calculations", "", "Tenfold", &model.FormulaSpec{Type: "expression", Source: "[" + s.count + "] * 10"})
	}

	for i := range orders {
		order := s.task(s.orders, fmt.Sprintf("Order %d", i+1))
		s.orderIDs = append(s.orderIDs, order)
		for j := range linesPerOrder {
			line := s.task(s.lines, fmt.Sprintf("Line %d.%d", i+1, j+1))
			s.lineIDs = append(s.lineIDs, line)
			s.link(s.boss, line, order)
			s.set(s.boss, s.lines, line, s.qty, "2")
			s.set(s.boss, s.lines, line, s.price, fmt.Sprint(10+j))
		}
	}

	s.shown = map[string][]string{
		s.lines:  {"name", s.qty, s.price, s.amount, s.doubled},
		s.orders: {"name", s.net, s.priced, s.count, s.perLine, s.tenfold},
	}

	s.addClerk()
	s.addMember(s.viewer, "user")
	s.connect()

	return s
}

// countingAuth lets every submission through the rate limits.
type countingAuth struct{ store.AuthStore }

func (countingAuth) Incr(string, time.Duration) (int64, error) { return 1, nil }

func rollupOver(tableID, link, source, op string) *model.FormulaSpec {
	return &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: tableID}, {Type: "link", Value: link}, {Type: "source", Value: source}, {Type: "op", Value: op},
	}}
}

func (s *realtimeScene) table(name string) string {
	s.t.Helper()

	table, appErr := s.a.CreateWorkspaceTable(context.Background(), s.ws, name, false, "", s.boss, false, false, "", "", false)
	if appErr != nil {
		s.t.Fatalf("table %s: %v", name, appErr)
	}

	return table.ID
}

func (s *realtimeScene) field(tableID, fieldType, linked, name string, formula *model.FormulaSpec) string {
	s.t.Helper()

	header, appErr := s.a.CreateWorkspaceTableField(context.Background(), s.ws, tableID, fieldType, linked, s.boss, "", linked != "", name, "Lines", "", formula)
	if appErr != nil {
		s.t.Fatalf("field %s: %v", name, appErr)
	}

	return header.Name
}

// linkBack is the link a rollup of tableID reads the rows of from through.
func (s *realtimeScene) linkBack(tableID, from string) string {
	s.t.Helper()

	sources, appErr := s.a.GetRollupSources(context.Background(), s.ws, tableID, s.boss)
	if appErr != nil {
		s.t.Fatalf("rollup sources: %v", appErr)
	}

	for _, source := range sources {
		if source.TableID == from && !source.Lookup {
			return source.LinkField
		}
	}

	s.t.Fatalf("no rollup of %s reads %s: %+v", tableID, from, sources)

	return ""
}

func (s *realtimeScene) task(tableID, name string) string {
	s.t.Helper()

	task, appErr := s.a.CreateWorkspaceTask(context.Background(), s.ws, tableID, name, "", "", model.NewTaskFields{}, s.boss, "")
	if appErr != nil {
		s.t.Fatalf("task %s: %v", name, appErr)
	}

	return fmt.Sprint((*task)["id"])
}

func (s *realtimeScene) link(user model.User, line, order string, remove ...string) {
	s.t.Helper()

	var add []string
	if order != "" {
		add = []string{order}
	}

	if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.lines, line, s.order, add, remove, user, false); appErr != nil {
		s.t.Fatalf("link %s to %s: %v", line, order, appErr)
	}
}

func (s *realtimeScene) set(user model.User, tableID, taskID, field, value string) {
	s.t.Helper()

	if _, appErr := s.a.UpdateWorkspaceTask(context.Background(), s.ws, tableID, taskID, field, value, user, "", false); appErr != nil {
		s.t.Fatalf("set %s of %s to %s: %v", field, taskID, value, appErr)
	}
}

func (s *realtimeScene) addMember(user model.User, role string) {
	s.t.Helper()

	var name string
	if err := s.db.QueryRow("SELECT name FROM workspace_roles WHERE workspace_id = ? AND name LIKE ? LIMIT 1", s.ws, "%"+role+"%").Scan(&name); err != nil {
		name = role
	}

	_, err := s.db.Exec("INSERT INTO workspace_members (id, user_id, workspace_id, role, date_joined) VALUES (?, ?, ?, ?, ?)",
		model.NewID(), user.ID, s.ws, name, time.Now().UnixMilli())
	if err != nil {
		s.t.Fatalf("member %s: %v", user.Username, err)
	}
}

// addClerk gives the clerk a per-table role that hides the lines' price.
func (s *realtimeScene) addClerk() {
	s.t.Helper()

	roleID := model.NewID()
	_, err := s.db.Exec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, 'clerk', 'Clerk', '', ?, 1, 0, 0)",
		roleID, s.ws, "update_task create_task delete_task")
	if err != nil {
		s.t.Fatalf("clerk role: %v", err)
	}

	err = s.a.Store.Workspace.UpdateFieldPermissionsForRole(context.Background(), roleID, s.ws, []model.FieldPermission{
		{ID: model.NewID(), RoleID: roleID, WorkspaceID: s.ws, TableID: s.lines, FieldName: s.price, Access: model.FieldAccessHidden},
	})
	if err != nil {
		s.t.Fatalf("clerk fields: %v", err)
	}

	s.a.WorkspaceRoles = &limitedRoles{linesTable: s.lines, orderField: s.order, orders: s.orderIDs[:1]}
	s.addMember(s.clerk, "clerk")
}

func (s *realtimeScene) connect() {
	hub := &Hub{clients: map[*Client]bool{}}
	s.clients = map[string]*Client{}
	for _, u := range []model.User{s.boss, s.clerk, s.viewer} {
		c := &Client{hub: hub, user: u.ID, send: make(chan []byte, 100000)}
		hub.clients[c] = true
		s.clients[u.ID] = c
	}

	s.a.Server.NotificationHub = hub
}

// heard drains what a user was sent.
func (s *realtimeScene) heard(user model.User) []map[string]any {
	var changes []map[string]any
	for {
		select {
		case msg := <-s.clients[user.ID].send:
			var event model.WebsocketEvent
			_ = json.Unmarshal(msg, &event)
			changes = append(changes, event.Data)
		default:
			return changes
		}
	}
}

// grid is the rows of a table a user's grid holds, by id.
type grid map[string]map[string]any

func (s *realtimeScene) load(user model.User, tableID string) grid {
	s.t.Helper()

	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, tableID, "", model.FilterPayload{Limit: 500}, user, false)
	if appErr != nil {
		s.t.Fatalf("load %s for %s: %v", tableID, user.Username, appErr)
	}

	// The rows as the browser holds them, read from JSON.
	var data []map[string]any
	raw, _ := json.Marshal(table.DataBase)
	if err := json.Unmarshal(raw, &data); err != nil {
		s.t.Fatalf("rows of %s: %v", tableID, err)
	}

	rows := grid{}
	for _, row := range data {
		rows[fmt.Sprint(row["id"])] = row
	}

	if user.ID == s.clerk.ID {
		s.checkNothingHidden("a reload", []map[string]any{{"table_id": tableID, "rows": table.DataBase}})
	}

	return rows
}

// apply puts what a user heard into the grids they hold, as the browser does:
// a row's change is merged over what is shown, a dropped row goes, and a
// table told to read its rows again is read.
func (s *realtimeScene) apply(user model.User, grids map[string]grid, changes []map[string]any) {
	for _, change := range changes {
		tableID, _ := change["table_id"].(string)
		rows, open := grids[tableID]
		if !open {
			continue
		}

		switch change["type"] {
		case "task_created", "task_updated":
			task, _ := change["task"].(map[string]any)
			if task == nil {
				continue
			}

			id := fmt.Sprint(task["id"])
			merged := maps.Clone(rows[id])
			if merged == nil {
				merged = map[string]any{}
			}

			maps.Copy(merged, task)
			rows[id] = merged
		case "task_deleted":
			task, _ := change["task"].(map[string]any)
			delete(rows, fmt.Sprint(task["id"]))
			clearReferences(grids, fmt.Sprint(task["id"]))
		case "task_unassigned":
			delete(rows, fmt.Sprint(change["task_id"]))
		case "stored_values_refreshed":
			grids[tableID] = s.load(user, tableID)
		}
	}
}

// clearReferences takes a deleted row out of the link cells of every grid,
// as the browser does.
func clearReferences(grids map[string]grid, id string) {
	for _, rows := range grids {
		for _, row := range rows {
			for field, value := range row {
				if links, ok := value.([]any); ok {
					row[field] = slices.DeleteFunc(slices.Clone(links), func(l any) bool {
						link, _ := l.(map[string]any)
						return fmt.Sprint(link["id"]) == id
					})
				}
			}
		}
	}
}

// open is what each user has open: boss and clerk both tables, viewer the
// orders.
func (s *realtimeScene) open() map[string]map[string]grid {
	open := map[string]map[string]grid{
		s.boss.ID:   {s.lines: s.load(s.boss, s.lines), s.orders: s.load(s.boss, s.orders)},
		s.clerk.ID:  {s.lines: s.load(s.clerk, s.lines), s.orders: s.load(s.clerk, s.orders)},
		s.viewer.ID: {s.orders: s.load(s.viewer, s.orders)},
	}

	if s.products != "" {
		open[s.viewer.ID][s.products] = s.load(s.viewer, s.products)
	}

	s.heard(s.boss)
	s.heard(s.clerk)
	s.heard(s.viewer)

	return open
}

// addProducts gives every line a product, with rollups of the products'
// lines, and a lookup of the lines' product price.
func (s *realtimeScene) addProducts(names ...string) []string {
	s.t.Helper()

	s.products = s.table("Products")
	listPrice := s.field(s.products, "decimal", "", "List price", nil)
	productLink := s.field(s.lines, "link", s.products, "Product", nil)
	back := s.linkBack(s.products, s.lines)
	sold := s.field(s.products, "calculations", "", "Sold", rollupOver(s.lines, back, s.qty, "SUM"))
	used := s.field(s.products, "calculations", "", "Used", rollupOver(s.lines, back, "", "COUNT"))
	listed := s.field(s.lines, "calculations", "", "Listed", &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: s.products}, {Type: "link", Value: productLink}, {Type: "source", Value: listPrice}, {Type: "op", Value: "LOOKUP"},
	}})

	s.shown[s.products] = []string{"name", listPrice, sold, used}
	s.shown[s.lines] = append(s.shown[s.lines], listed)
	s.productLink, s.listPrice = productLink, listPrice

	var ids []string
	for _, name := range names {
		ids = append(ids, s.task(s.products, name))
	}

	for _, line := range s.lineIDs {
		if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.lines, line, productLink, ids[:1], nil, s.boss, false); appErr != nil {
			s.t.Fatalf("product link: %v", appErr)
		}
	}

	return ids
}

// settle applies what everyone heard and checks each grid against a reload,
// and that the clerk never heard the hidden price.
func (s *realtimeScene) settle(step string, open map[string]map[string]grid) {
	s.t.Helper()

	for _, user := range []model.User{s.boss, s.clerk, s.viewer} {
		changes := s.heard(user)
		if user.ID == s.clerk.ID {
			s.checkNothingHidden(step, changes)
		}

		s.apply(user, open[user.ID], changes)
		for tableID, rows := range open[user.ID] {
			s.compare(step, user, tableID, rows, s.load(user, tableID))
		}
	}

	checkStoredRollups(s.t, s.a, s.db, step, s.orders, s.lines, s.products)
}

func (s *realtimeScene) checkNothingHidden(step string, changes []map[string]any) {
	s.t.Helper()

	hidden := map[string][]string{s.lines: {s.price}}

	for _, change := range changes {
		rows, _ := change["rows"].([]map[string]any)
		if task, ok := change["task"].(map[string]any); ok {
			rows = append(rows, task)
		}

		tableID, _ := change["table_id"].(string)
		for _, row := range rows {
			for _, field := range hidden[tableID] {
				if v, ok := row[field]; ok {
					s.t.Errorf("%s: the clerk was sent the hidden %s = %v of %v", step, field, v, row["name"])
				}
			}
		}
	}
}

func (s *realtimeScene) compare(step string, user model.User, tableID string, held, fresh grid) {
	s.t.Helper()

	fields := s.shown[tableID]

	for _, id := range slices.Sorted(maps.Keys(fresh)) {
		if held[id] == nil {
			s.t.Errorf("%s: %s's grid of %s lacks row %s (%v) that a reload shows", step, user.Username, tableID, id, fresh[id]["name"])
			continue
		}

		for _, f := range fields {
			if f == "" {
				continue
			}

			got, want := fmt.Sprint(held[id][f]), fmt.Sprint(fresh[id][f])
			if got != want {
				s.t.Errorf("%s: %s's grid of %s row %v has %s = %s, a reload shows %s", step, user.Username, tableID, fresh[id]["name"], f, got, want)
			}
		}
	}

	for id, row := range held {
		if fresh[id] == nil {
			s.t.Errorf("%s: %s's grid of %s still holds row %s (%v) a reload does not show", step, user.Username, tableID, id, row["name"])
		}
	}
}

// netOf is an order's total as a reload shows it to boss.
func (s *realtimeScene) netOf(order string) string {
	return fmt.Sprint(s.load(s.boss, s.orders)[order][s.net])
}

// header is a field of a table as the grid's headers give it.
func (s *realtimeScene) header(tableID, name string) model.WorkspaceHeaders {
	s.t.Helper()

	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, tableID, "", model.FilterPayload{Limit: 1}, s.boss, false)
	if appErr != nil {
		s.t.Fatalf("headers of %s: %v", tableID, appErr)
	}

	for _, h := range table.Headers {
		if h.Name == name {
			return h
		}
	}

	s.t.Fatalf("no field %s in %s", name, tableID)

	return model.WorkspaceHeaders{}
}

// linkedTable is the table a link or select field of tableID picks from.
func (s *realtimeScene) linkedTable(tableID, field string) string {
	s.t.Helper()

	linked, err := s.a.Store.Workspace.GetLinkedTableID(tableID, field)
	if err != nil {
		s.t.Fatalf("linked table of %s: %v", field, err)
	}

	return linked
}

func (s *realtimeScene) appField(tableID, name, fieldType string) model.WorkspaceAppSectionField {
	h := s.header(tableID, name)

	return model.WorkspaceAppSectionField{ID: model.NewID(), HeaderName: name, Label: name, Visible: true, FieldType: fieldType,
		LinkedID: h.LinkedID, ParentTableID: h.ParentTableID}
}

// submitLine sends a line of order through an app whose one section adds
// lines.
func (s *realtimeScene) submitLine(order, qty, price string) {
	s.t.Helper()

	ctx := context.Background()
	section := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.lines, Name: "Line", SectionType: "form", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{
			{ID: model.NewID(), HeaderName: "name", Label: "Name", Visible: true, FieldType: "text"},
			s.appField(s.lines, s.qty, "number"), s.appField(s.lines, s.price, "decimal"), s.appField(s.lines, s.order, "link"),
		}}

	app, appErr := s.a.CreateWorkspaceApp(ctx, s.ws, model.WorkspaceApp{Name: "Lines", Sections: []model.WorkspaceAppSection{section}}, s.boss)
	if appErr != nil {
		s.t.Fatalf("app: %v", appErr)
	}

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: section.ID, TableID: s.lines, WorkspaceID: s.ws,
		Fields: map[string]any{"name": "From the app", s.qty: qty, s.price: price, s.order: order}}}}
	if _, appErr := s.a.SubmitPublicApp(ctx, app.PublicToken, req, &s.boss, ""); appErr != nil {
		s.t.Fatalf("app submit: %v", appErr)
	}
}

// sendLineForm sends a line of order through a form of the lines.
func (s *realtimeScene) sendLineForm(order, qty, price string) {
	s.t.Helper()

	ctx := context.Background()
	field := func(name string, i int) model.WorkspaceFormField {
		return model.WorkspaceFormField{ID: model.NewID(), HeaderName: name, Label: name, Visible: true, SortOrder: i}
	}

	form, appErr := s.a.CreateForm(ctx, s.ws, s.lines, model.WorkspaceForm{Name: "Line", Title: "Line"},
		[]model.WorkspaceFormField{field("name", 0), field(s.qty, 1), field(s.price, 2), field(s.order, 3)}, s.boss)
	if appErr != nil {
		s.t.Fatalf("form: %v", appErr)
	}

	req := model.FormSubmitRequest{Fields: []model.FormValue{{Name: "name", Value: "From the form"}, {Name: s.qty, Value: qty}, {Name: s.price, Value: price}, {Name: s.order, Value: order}}}
	if _, appErr := s.a.SubmitForm(ctx, form.PublicToken, req, &s.boss); appErr != nil {
		s.t.Fatalf("form submit: %v", appErr)
	}
}

func TestEveryGridMatchesAReloadAfterAnAppAddsALine(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	open := s.open()

	before := s.netOf(s.orderIDs[0])
	s.submitLine(s.orderIDs[0], "4", "5")
	if after := s.netOf(s.orderIDs[0]); after == before {
		t.Fatalf("the order's total stayed %s", after)
	}

	s.settle("an app adds a line to the first order", open)
}

func TestEveryGridMatchesAReloadAfterAFormAddsALine(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	open := s.open()

	before := s.netOf(s.orderIDs[0])
	s.sendLineForm(s.orderIDs[0], "4", "5")
	if after := s.netOf(s.orderIDs[0]); after == before {
		t.Fatalf("the order's total stayed %s", after)
	}

	s.settle("a form adds a line to the first order", open)
}

// A field's name is the table's, so everyone who sees the table hears it,
// whichever view renamed it, except those its value is hidden from.
func TestARenamedFieldReachesEveryoneWhoSeesItsTable(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	s.open()

	var viewID string
	if err := s.db.QueryRow("SELECT id FROM workspace_view WHERE table_id = ? LIMIT 1", s.lines).Scan(&viewID); err != nil {
		t.Fatalf("view: %v", err)
	}

	renamed := func(user model.User) []string {
		var names []string
		for _, change := range s.heard(user) {
			if change["type"] == "field_renamed" {
				names = append(names, fmt.Sprint(change["field_name"], "=", change["display_name"]))
			}
		}

		return names
	}

	for _, field := range []string{s.qty, s.price} {
		if _, appErr := s.a.UpdateDisplayName(context.Background(), s.ws, s.lines, viewID, "Renamed", field, true, s.boss); appErr != nil {
			t.Fatalf("rename: %v", appErr)
		}
	}

	both := []string{s.qty + "=Renamed", s.price + "=Renamed"}
	if got := renamed(s.viewer); !slices.Equal(got, both) {
		t.Errorf("viewer heard %v, want %v", got, both)
	}

	if got := renamed(s.clerk); !slices.Equal(got, both[:1]) {
		t.Errorf("clerk heard %v, want only the quantity's new name, as the price is hidden", got)
	}
}

func TestANewRollupFieldHasTheOrdersReadTheirRowsAgain(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	s.heard(s.boss)
	s.heard(s.viewer)

	s.field(s.orders, "calculations", "", "Prices", rollupOver(s.lines, s.linkBack(s.orders, s.lines), s.price, "SUM"))

	for _, user := range []model.User{s.boss, s.viewer} {
		var refreshed bool
		for _, change := range s.heard(user) {
			refreshed = refreshed || change["type"] == "stored_values_refreshed" && change["table_id"] == s.orders
		}

		if !refreshed {
			t.Errorf("%s was not told to read the orders again after a rollup field was added", user.Username)
		}
	}
}

func TestTheTableListCountsOnlyTheRowsAScopedMemberSees(t *testing.T) {
	s := newRealtimeScene(t, 3, 2, false)

	tables, appErr := s.a.GetWorkspaceTables(context.Background(), s.ws, s.clerk, "", 1, 100)
	if appErr != nil {
		t.Fatalf("GetWorkspaceTables: %v", appErr)
	}

	for _, table := range tables {
		if table.ID != s.lines {
			continue
		}

		if len(table.DataBase) != 2 || table.Total != 2 || table.RootTotal != 2 {
			t.Errorf("clerk was sent %d rows with totals %d and %d, want the 2 of the first order", len(table.DataBase), table.Total, table.RootTotal)
		}

		return
	}

	t.Fatal("the lines table was not listed")
}

// A link's back link names the field it pairs with, which says nothing to
// one who may not see that field but its internal name.
func TestTheTableListNamesNoHiddenFieldABackLinkPairsWith(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)

	var roleID string
	if err := s.db.QueryRow("SELECT id FROM workspace_roles WHERE workspace_id = ? AND name = 'clerk'", s.ws).Scan(&roleID); err != nil {
		t.Fatalf("clerk role: %v", err)
	}

	err := s.a.Store.Workspace.UpdateFieldPermissionsForRole(context.Background(), roleID, s.ws, []model.FieldPermission{
		{ID: model.NewID(), RoleID: roleID, WorkspaceID: s.ws, TableID: s.lines, FieldName: s.order, Access: model.FieldAccessHidden},
	})
	if err != nil {
		t.Fatalf("clerk fields: %v", err)
	}

	pairedName := func(user model.User) string {
		tables, appErr := s.a.GetWorkspaceTables(context.Background(), s.ws, user, "nav", 0, 0)
		if appErr != nil {
			t.Fatalf("GetWorkspaceTables: %v", appErr)
		}

		for _, table := range tables {
			for _, h := range table.Headers {
				if table.ID == s.orders && h.ParentTableID == s.lines {
					return h.LinkedName
				}
			}
		}

		t.Fatalf("%s was sent no back link from the orders to the lines", user.Username)

		return ""
	}

	if got := pairedName(s.boss); got != s.order {
		t.Fatalf("boss was sent the back link paired with %q, want %q", got, s.order)
	}

	if got := pairedName(s.clerk); got != "" {
		t.Errorf("clerk was sent the back link paired with %q, a field hidden from them", got)
	}
}

func TestSortingOnALinkToAHiddenTableDoesNotOrderByItsNames(t *testing.T) {
	s := newRealtimeScene(t, 3, 2, false)
	roles := s.a.WorkspaceRoles.(*limitedRoles)
	roles.orders = s.orderIDs

	lineIDs := func(user model.User, direction string) []any {
		table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, s.lines, "", model.FilterPayload{
			Limit: 500,
			Sort:  []model.SortParam{{Field: s.order, Direction: direction}},
		}, user, false)
		if appErr != nil {
			s.t.Fatalf("GetFilteredTableData: %v", appErr)
		}

		var ids []any
		for _, row := range table.DataBase {
			ids = append(ids, row["id"])
		}

		return ids
	}

	if slices.Equal(lineIDs(s.boss, "asc"), lineIDs(s.boss, "desc")) {
		t.Fatal("sorting on the link does not order the lines for someone who sees the orders")
	}

	roles.hideTable = s.orders
	if got, reversed := lineIDs(s.clerk, "asc"), lineIDs(s.clerk, "desc"); !slices.Equal(got, reversed) {
		t.Errorf("the clerk, who cannot see the orders, got %v ascending and %v descending, want the same order as the names must not decide it", got, reversed)
	}
}

func TestEveryGridMatchesAReloadAfterAFormulaChanges(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	open := s.open()

	formula := &model.FormulaSpec{Type: "expression", Source: "[" + s.qty + "] * [" + s.price + "] * 3"}
	if appErr := s.a.UpdateCalculationsField(context.Background(), s.ws, s.lines, s.amount, formula, s.boss); appErr != nil {
		t.Fatalf("formula: %v", appErr)
	}

	s.settle("boss changes the amount's formula", open)
}

// Renaming an option a calculation reads stores the calculation again, and
// a total of it in the orders with it.
func TestEveryGridMatchesAReloadAfterAnOptionIsRenamed(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	ctx := context.Background()

	kind := s.field(s.lines, "single select", "", "Kind", nil)
	big, appErr := s.a.AddFieldValue(ctx, s.ws, s.lines, "Big", kind, s.boss)
	if appErr != nil {
		t.Fatalf("option: %v", appErr)
	}

	bonus := s.field(s.lines, "calculations", "", "Bonus", &model.FormulaSpec{Type: "expression", Source: "IF([" + kind + "] = \"Big\", [" + s.qty + "], 0)"})
	bonuses := s.field(s.orders, "decimal", "", "Bonuses", nil)
	_, appErr = s.a.SaveTableRules(ctx, s.ws, s.orders, model.TableRules{Totals: []model.TableTotalRule{
		{TargetField: s.net, LinesTableID: s.lines, SourceField: s.amount, Op: "SUM"},
		{TargetField: bonuses, LinesTableID: s.lines, SourceField: bonus, Op: "SUM"},
	}}, s.boss)
	if appErr != nil {
		t.Fatalf("totals: %v", appErr)
	}

	s.shown[s.lines] = append(s.shown[s.lines], bonus)
	s.shown[s.orders] = append(s.shown[s.orders], bonuses)
	s.set(s.boss, s.lines, s.lineIDs[0], kind, big.ID)

	open := s.open()
	if got := fmt.Sprint(open[s.boss.ID][s.orders][s.orderIDs[0]][bonuses]); got != "2.00" {
		t.Fatalf("the first order's bonuses are %s, want 2.00", got)
	}

	s.set(s.boss, s.linkedTable(s.lines, kind), big.ID, "name", "Huge")
	s.settle("boss renames the option a bonus reads", open)
}

// Deleting an option empties the cells that held it, which the browsers that
// do not clear them themselves, the deleting tab's and a user under a row
// rule's, hear of only through the table that reads it.
func TestEveryGridMatchesAReloadAfterAnOptionIsDeleted(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	ctx := context.Background()

	kind := s.field(s.lines, "single select", "", "Kind", nil)
	big, appErr := s.a.AddFieldValue(ctx, s.ws, s.lines, "Big", kind, s.boss)
	if appErr != nil {
		t.Fatalf("option: %v", appErr)
	}

	bonus := s.field(s.lines, "calculations", "", "Bonus", &model.FormulaSpec{Type: "expression", Source: "IF([" + kind + "] = \"Big\", 10, 1)"})
	s.shown[s.lines] = append(s.shown[s.lines], kind, bonus)
	s.set(s.boss, s.lines, s.lineIDs[0], kind, big.ID)

	open := s.open()
	if got := fmt.Sprint(open[s.clerk.ID][s.lines][s.lineIDs[0]][bonus]); got != "10" {
		t.Fatalf("the clerk's first line has bonus %s, want 10", got)
	}

	if _, appErr := s.a.DeleteWorkspaceTask(ctx, s.ws, s.linkedTable(s.lines, kind), big.ID, s.boss); appErr != nil {
		t.Fatalf("delete option: %v", appErr)
	}

	s.settle("boss deletes the option a bonus reads", open)
}

func TestEveryGridMatchesAReloadWhenAChangeReachesManyRows(t *testing.T) {
	s := newRealtimeScene(t, 60, 1, true)
	products := s.addProducts("Widget")
	open := s.open()

	s.set(s.boss, s.products, products[0], s.listPrice, "99")
	s.settle("boss prices the product all 60 lines look up", open)
}

// Changes sent apart from the writes, one after another, still leave every
// grid as a reload shows it, and still send the clerk no hidden value.
func TestEveryGridMatchesAReloadWhenChangesAreSentApartFromTheWrites(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	products := s.addProducts("Widget", "Gadget")
	s.a.publishes = newPublishQueue()
	open := s.open()

	for i, line := range s.lineIDs {
		s.set(s.boss, s.lines, line, s.qty, fmt.Sprint(5+i))
	}

	s.set(s.boss, s.products, products[0], s.listPrice, "7")
	line := s.task(s.lines, "Line 1.3")
	s.link(s.boss, line, s.orderIDs[0])
	s.deleteLine(s.lineIDs[1])
	s.a.publishes.wait()
	s.settle("boss edits, prices, adds and deletes while the changes are sent apart", open)
}

// The clerk sees only some lines, so the orders' rollups count fewer for
// the clerk, and a calculation over them must follow the clerk's count.
func TestARestrictedGridFollowsItsOwnRollupsAfterALineIsAdded(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	open := s.open()

	line := s.task(s.lines, "Line 1.3")
	s.settle("boss adds a line", open)

	s.link(s.boss, line, s.orderIDs[0])
	s.settle("boss puts the line in the first order", open)

	if got := fmt.Sprint(open[s.clerk.ID][s.orders][s.orderIDs[0]][s.tenfold]); got != "30" {
		t.Errorf("the clerk's first order shows tenfold %s, want 30 for its 3 lines", got)
	}
}

func (s *realtimeScene) deleteLine(line string) {
	s.t.Helper()

	if _, appErr := s.a.DeleteWorkspaceTask(context.Background(), s.ws, s.lines, line, s.boss); appErr != nil {
		s.t.Fatalf("delete %s: %v", line, appErr)
	}
}

func TestEveryGridMatchesAReloadAfterALineIsDeleted(t *testing.T) {
	for _, rollups := range []bool{false, true} {
		t.Run(fmt.Sprint("rollups ", rollups), func(t *testing.T) {
			s := newRealtimeScene(t, 2, 2, rollups)
			open := s.open()

			s.deleteLine(s.lineIDs[0])
			s.settle("boss deletes a line of the first order", open)

			if _, appErr := s.a.DeleteWorkspaceTask(context.Background(), s.ws, s.orders, s.orderIDs[0], s.boss); appErr != nil {
				t.Fatalf("delete the order: %v", appErr)
			}

			s.settle("boss deletes the first order with its lines", open)
		})
	}
}

// Shelves read no rollup of the lines, so only the deletion itself tells a
// shelf's link cell its line is gone.
func TestEveryGridMatchesAReloadAfterALineOnAShelfIsDeleted(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	shelves := s.table("Shelves")
	shelfLink := s.field(s.lines, "link", shelves, "Shelf", nil)
	shelf := s.task(shelves, "Top shelf")
	for _, line := range []string{s.lineIDs[0], s.lineIDs[2]} {
		if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.lines, line, shelfLink, []string{shelf}, nil, s.boss, false); appErr != nil {
			t.Fatalf("shelf link: %v", appErr)
		}
	}

	s.shown[shelves] = []string{"name"}
	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, shelves, "", model.FilterPayload{Limit: 1}, s.boss, false)
	if appErr != nil {
		t.Fatalf("shelves: %v", appErr)
	}

	for _, h := range table.Headers {
		if h.LinkedID != "" && !h.SingleSelect {
			s.shown[shelves] = append(s.shown[shelves], h.Name)
		}
	}

	open := s.open()
	open[s.clerk.ID][shelves] = s.load(s.clerk, shelves)
	open[s.boss.ID][shelves] = s.load(s.boss, shelves)

	s.deleteLine(s.lineIDs[0])
	s.settle("boss deletes a line the clerk sees on a shelf", open)
}

// A line stays with its order, so a move is between products.
func TestEveryGridMatchesAReloadAfterALineMovesToAnotherProduct(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	products := s.addProducts("Widget", "Gadget")
	open := s.open()

	for _, line := range []string{s.lineIDs[0], s.lineIDs[2]} {
		if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.lines, line, s.productLink, products[1:], products[:1], s.boss, false); appErr != nil {
			t.Fatalf("move: %v", appErr)
		}

		s.settle("boss moves a line to another product", open)
	}
}

func TestEveryGridMatchesAReloadAfterAnOrderGoesWithTheLinesItsProductsTotal(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	s.addProducts("Widget", "Gadget")
	open := s.open()

	if _, appErr := s.a.DeleteWorkspaceTask(context.Background(), s.ws, s.orders, s.orderIDs[0], s.boss); appErr != nil {
		t.Fatalf("delete the order: %v", appErr)
	}

	s.settle("boss deletes an order whose lines a product totals", open)
}

func TestEveryGridMatchesAReloadAsAnOrderIsSubmittedCancelledAndAmended(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	s.a.Store.Storage = noStorages{}
	s.shown[s.orders] = append(s.shown[s.orders], "document_state")
	s.shown[s.lines] = append(s.shown[s.lines], "document_state")
	open := s.open()
	ctx := context.Background()

	for _, to := range []string{model.DocumentSubmitted, model.DocumentCancelled} {
		if _, appErr := s.a.MoveDocument(ctx, s.ws, s.orders, s.orderIDs[0], to, s.boss); appErr != nil {
			t.Fatalf("move to %s: %v", to, appErr)
		}

		s.settle("boss moves the first order to "+to, open)
	}

	if _, appErr := s.a.AmendDocument(ctx, s.ws, s.orders, s.orderIDs[0], s.boss); appErr != nil {
		t.Fatalf("amend: %v", appErr)
	}

	s.settle("boss amends the first order", open)
}

// noStorages is a server without file storages, so an amended document has
// no files to copy.
type noStorages struct{ store.StorageStore }

func (noStorages) GetAll() ([]model.Storage, error) { return nil, nil }

func TestEveryGridMatchesAReloadAfterAGridEdit(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	open := s.open()

	s.set(s.boss, s.lines, s.lineIDs[0], s.price, "25")
	s.settle("boss edits a price", open)

	s.set(s.boss, s.lines, s.lineIDs[1], s.qty, "5")
	s.settle("boss edits a quantity", open)

	s.set(s.clerk, s.lines, s.lineIDs[0], s.qty, "3")
	s.settle("clerk edits a quantity", open)
}

// Two clerks online hold the same role, so they share the copy made for it:
// each grid still matches what a reload shows its clerk.
func TestEveryClerkOnlineMatchesAReloadAfterAGridEdit(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	second := createRealUser(t, s.a, "clerk2", model.SystemUserRoleId)
	s.addMember(second, "clerk")

	hub := s.a.Server.NotificationHub
	s.clients[second.ID] = &Client{hub: hub, user: second.ID, send: make(chan []byte, 100000)}
	hub.clients[s.clients[second.ID]] = true

	open := s.open()
	held := map[string]grid{s.lines: s.load(second, s.lines), s.orders: s.load(second, s.orders)}
	s.heard(second)

	s.set(s.boss, s.lines, s.lineIDs[0], s.price, "25")
	s.set(s.boss, s.lines, s.lineIDs[1], s.qty, "5")
	s.set(s.clerk, s.lines, s.lineIDs[0], s.qty, "3")
	s.settle("edits with two clerks online", open)

	changes := s.heard(second)
	s.checkNothingHidden("the second clerk", changes)
	s.apply(second, held, changes)
	for tableID, rows := range held {
		s.compare("the second clerk", second, tableID, rows, s.load(second, tableID))
	}
}

// A product every line names gains one more line: only the product's own
// rollups change, so the other lines are not sent again and no grid has to
// read its rows again.
func TestALinkToARowAThousandRowsLinkToSendsOnlyWhatChanged(t *testing.T) {
	s := newRealtimeScene(t, 1, 0, false)
	products := s.addProducts("Widget")
	ctx := context.Background()

	s.a.Server.NotificationHub = nil
	for i := range 1000 {
		line := s.task(s.lines, fmt.Sprintf("Line %d", i+1))
		if _, appErr := s.a.ChangeTaskLinks(ctx, s.ws, s.lines, line, s.productLink, products, nil, s.boss, false); appErr != nil {
			t.Fatalf("product link: %v", appErr)
		}
	}

	line := s.task(s.lines, "Line 1001")
	s.connect()

	if _, appErr := s.a.ChangeTaskLinks(ctx, s.ws, s.lines, line, s.productLink, products, nil, s.boss, false); appErr != nil {
		t.Fatalf("product link: %v", appErr)
	}

	heard := s.heard(s.boss)
	for _, change := range heard {
		if change["type"] == "stored_values_refreshed" {
			t.Errorf("a link to the product had %s read again", change["table_id"])
		}
	}

	if len(heard) > 6 {
		t.Errorf("a link to the product sent %d changes, want the line and the product only", len(heard))
	}
}

// A line's quantity changes its order's rollups and the calculations over
// them, but not the order's name, so the other lines that look the name up
// are not sent again.
func TestAnEditSendsAgainOnlyTheRowsThatReadWhatItChanged(t *testing.T) {
	s := newRealtimeScene(t, 1, 3, true)
	orderName := s.field(s.lines, "calculations", "", "Order name", &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: s.orders}, {Type: "link", Value: s.order}, {Type: "source", Value: "name"}, {Type: "op", Value: "LOOKUP"},
	}})
	s.shown[s.lines] = append(s.shown[s.lines], orderName)
	open := s.open()

	s.set(s.boss, s.lines, s.lineIDs[0], s.qty, "4")

	changes := s.heard(s.boss)
	for _, change := range changes {
		task, _ := change["task"].(map[string]any)
		if change["table_id"] == s.lines && task != nil && task["id"] != s.lineIDs[0] {
			t.Errorf("the line %v was sent again, though the order name it looks up did not change", task["name"])
		}
	}

	s.apply(s.boss, open[s.boss.ID], changes)
	s.settle("boss edits a quantity", open)
}

// A line joining an order changes a total the order stores, so the lines
// that look that total up are sent again.
func TestEveryGridMatchesAReloadAfterALineJoinsAnOrderItsLinesLookUp(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	units := s.field(s.orders, "decimal", "", "Units", nil)
	_, appErr := s.a.SaveTableRules(context.Background(), s.ws, s.orders, model.TableRules{Totals: []model.TableTotalRule{
		{TargetField: s.net, LinesTableID: s.lines, SourceField: s.amount, Op: "SUM"},
		{TargetField: units, LinesTableID: s.lines, SourceField: s.qty, Op: "SUM"},
	}}, s.boss)
	if appErr != nil {
		t.Fatalf("totals: %v", appErr)
	}

	orderUnits := s.field(s.lines, "calculations", "", "Order units", &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: s.orders}, {Type: "link", Value: s.order}, {Type: "source", Value: units}, {Type: "op", Value: "LOOKUP"},
	}})
	s.shown[s.lines] = append(s.shown[s.lines], orderUnits)
	s.shown[s.orders] = append(s.shown[s.orders], units)

	line := s.task(s.lines, "Line 1.3")
	s.set(s.boss, s.lines, line, s.qty, "3")
	s.set(s.boss, s.lines, line, s.price, "7")
	open := s.open()

	s.link(s.boss, line, s.orderIDs[0])
	s.settle("boss puts a priced line in the first order", open)

	if got := fmt.Sprint(open[s.boss.ID][s.lines][s.lineIDs[0]][orderUnits]); got != "7.00" {
		t.Errorf("the first line looks up the order's units as %s, want 7.00", got)
	}
}

// A product's new price stores again what its lines work out from the price
// they look up, and the orders' rollups of that follow.
func TestEveryGridMatchesAReloadAfterAPriceTheLinesWorkOutFromChanges(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	products := s.addProducts("Widget")
	listed := s.shown[s.lines][len(s.shown[s.lines])-1]

	worth := s.field(s.lines, "calculations", "", "Worth", &model.FormulaSpec{Type: "expression", Source: "[" + s.qty + "] * [" + listed + "]"})
	worths := s.field(s.orders, "calculations", "", "Worths", rollupOver(s.lines, s.linkBack(s.orders, s.lines), worth, "SUM"))
	s.shown[s.lines] = append(s.shown[s.lines], worth)
	s.shown[s.orders] = append(s.shown[s.orders], worths)

	s.set(s.boss, s.products, products[0], s.listPrice, "3")
	open := s.open()

	s.set(s.boss, s.products, products[0], s.listPrice, "7")
	s.settle("boss prices the product the lines work their worth out from", open)

	if got := fmt.Sprint(open[s.boss.ID][s.orders][s.orderIDs[0]][worths]); got != "28" {
		t.Errorf("the first order's worths are %s, want 28 for 2 lines of 2 at 7", got)
	}
}

// newLinesShop makes orders and lines, linked both ways, with no table marked
// as lines yet.
func newLinesShop(t *testing.T) *realtimeScene {
	t.Helper()

	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.Store.Auth = countingAuth{}

	s := &realtimeScene{t: t, a: a, db: database}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)

	workspace, appErr := a.CreateProjectWorkspace(s.boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	s.ws = workspace.ID
	s.orders = s.table("Orders")
	s.lines = s.table("Lines")
	s.order = s.field(s.lines, "link", s.orders, "Order", nil)

	return s
}

// orderApp is an app with a section of orders and one of lines.
type orderApp struct {
	app           *model.WorkspaceApp
	orders, lines model.WorkspaceAppSection
}

func (s *realtimeScene) saveOrderApp(ordersType, linesType string) *orderApp {
	s.t.Helper()

	section := func(tableID, sectionType string) model.WorkspaceAppSection {
		return model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: tableID, Name: sectionType, SectionType: sectionType, AllowCreate: true,
			Fields: []model.WorkspaceAppSectionField{{ID: model.NewID(), HeaderName: "name", Label: "Name", Visible: true, FieldType: "text"}}}
	}

	o := &orderApp{orders: section(s.orders, ordersType), lines: section(s.lines, linesType)}
	app, appErr := s.a.CreateWorkspaceApp(context.Background(), s.ws, model.WorkspaceApp{Name: "Orders", Sections: []model.WorkspaceAppSection{o.orders, o.lines}}, s.boss)
	if appErr != nil {
		s.t.Fatalf("app: %v", appErr)
	}

	o.app = app

	return o
}

// retype saves the app again with its sections of the given types.
func (s *realtimeScene) retype(o *orderApp, ordersType, linesType string) {
	s.t.Helper()

	o.orders.SectionType, o.lines.SectionType = ordersType, linesType
	o.app.Sections = []model.WorkspaceAppSection{o.orders, o.lines}
	if _, appErr := s.a.UpdateWorkspaceApp(context.Background(), o.app.ID, s.ws, *o.app, s.boss); appErr != nil {
		s.t.Fatalf("save the app: %v", appErr)
	}
}

func (s *realtimeScene) submitOrder(o *orderApp, lines int) *model.AppError {
	sections := []model.AppSectionSubmit{{SectionID: o.orders.ID, TableID: s.orders, WorkspaceID: s.ws, Fields: map[string]any{"name": "Order A"}}}
	for i := range lines {
		sections = append(sections, model.AppSectionSubmit{SectionID: o.lines.ID, TableID: s.lines, WorkspaceID: s.ws, Fields: map[string]any{"name": fmt.Sprint("Line ", i+1)}})
	}

	_, appErr := s.a.SubmitPublicApp(context.Background(), o.app.PublicToken, model.AppSubmitRequest{Sections: sections}, &s.boss, "")

	return appErr
}

// linesOf is the table tableID is marked as the lines of, or "".
func (s *realtimeScene) linesOf(tableID string) string {
	s.t.Helper()

	rules, err := s.a.Store.Workspace.GetTableRules(context.Background(), []string{tableID})
	if err != nil {
		s.t.Fatalf("rules of %s: %v", tableID, err)
	}

	for _, r := range rules {
		if r.TableID == tableID {
			return r.LinesOfTableID
		}
	}

	return ""
}

func (s *realtimeScene) placedLines() int {
	s.t.Helper()

	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM workspace_line_positions WHERE table_id = ?", s.lines).Scan(&n); err != nil {
		s.t.Fatalf("places: %v", err)
	}

	return n
}

func TestAnAppSavesItsLinesAsLinesOfItsFormAndSubmitsSeveral(t *testing.T) {
	s := newLinesShop(t)
	o := s.saveOrderApp("form", "repeating")

	if got := s.linesOf(s.lines); got != s.orders {
		t.Fatalf("lines are the lines of %q, want orders", got)
	}

	for _, n := range []int{2, 3} {
		before := s.placedLines()
		if appErr := s.submitOrder(o, n); appErr != nil {
			t.Fatalf("submit an order with %d lines: %v", n, appErr)
		}

		if got := s.placedLines() - before; got != n {
			t.Errorf("%d lines placed, want %d", got, n)
		}
	}
}

// The builder saves an app as it is built, so a save may briefly have the
// form and the repeating section the wrong way round.
func TestAnAppSavedWithItsSectionsSwappedOnceStillSubmitsAnOrderWithTwoLines(t *testing.T) {
	s := newLinesShop(t)
	for i := range 2 {
		order := s.task(s.orders, fmt.Sprint("Order ", i+1))
		for j := range 2 {
			s.link(s.boss, s.task(s.lines, fmt.Sprintf("Line %d.%d", i+1, j+1)), order)
		}
	}

	o := s.saveOrderApp("repeating", "form")
	if got := s.linesOf(s.orders); got != "" {
		t.Fatalf("orders, each with two lines, were marked as the lines of %q", got)
	}

	s.retype(o, "form", "repeating")
	if got := s.linesOf(s.lines); got != s.orders {
		t.Fatalf("lines are the lines of %q, want orders", got)
	}

	if appErr := s.submitOrder(o, 2); appErr != nil {
		t.Fatalf("app submit: %v", appErr)
	}
}

func TestAnAppSavedWithItsSectionsSwappedDoesNotMarkTheParentOfItsLines(t *testing.T) {
	s := newLinesShop(t)
	o := s.saveOrderApp("form", "repeating")
	s.retype(o, "repeating", "form")

	if got := s.linesOf(s.orders); got != "" {
		t.Fatalf("orders were marked as the lines of %q, their own lines", got)
	}

	if got := s.linesOf(s.lines); got != s.orders {
		t.Errorf("lines are the lines of %q, want orders still", got)
	}
}

func TestAnAppSaveDoesNotMarkATableWhoseRowsHaveTwoParents(t *testing.T) {
	s := newLinesShop(t)
	first, second := s.task(s.orders, "Order 1"), s.task(s.orders, "Order 2")
	shared, own := s.task(s.lines, "Shared"), s.task(s.lines, "Own")
	s.link(s.boss, shared, first)
	s.link(s.boss, shared, second)
	s.link(s.boss, own, first)

	s.saveOrderApp("form", "repeating")
	if got := s.linesOf(s.lines); got != "" {
		t.Fatalf("lines, one with two orders, were marked as the lines of %q", got)
	}

	if _, appErr := s.a.DeleteWorkspaceTask(context.Background(), s.ws, s.orders, first, s.boss); appErr != nil {
		t.Fatalf("delete the first order: %v", appErr)
	}

	left := s.load(s.boss, s.lines)
	if _, ok := left[shared]; !ok {
		t.Errorf("the line of two orders went with the first")
	}

	if _, ok := left[own]; !ok {
		t.Errorf("the first order's own line went with it")
	}
}

func TestRollupSourcesLeaveOutWhatTheUserCannotSee(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	roles := s.a.WorkspaceRoles.(*limitedRoles)

	priceOf := func(user model.User) bool {
		sources, appErr := s.a.GetRollupSources(context.Background(), s.ws, s.orders, user)
		if appErr != nil {
			t.Fatalf("sources of %s: %v", user.ID, appErr)
		}

		for _, source := range sources {
			if source.TableID != s.lines {
				continue
			}

			for _, f := range source.Fields {
				if f.Name == s.price {
					return true
				}
			}

			return false
		}

		t.Fatalf("no lines table in sources of %s: %+v", user.ID, sources)

		return false
	}

	if !priceOf(s.boss) {
		t.Fatalf("the admin should see the hidden price among the sources")
	}

	if priceOf(s.clerk) {
		t.Fatalf("the clerk's role hides the price, so it should not be listed")
	}

	roles.hideTable = s.lines

	sources, appErr := s.a.GetRollupSources(context.Background(), s.ws, s.orders, s.clerk)
	if appErr != nil {
		t.Fatalf("sources: %v", appErr)
	}

	if len(sources) != 0 {
		t.Fatalf("the clerk cannot read the lines table, so it should not be listed: %+v", sources)
	}
}

// Which lines a member sees follows the orders they see, so reassigning an
// order must bring its lines into or out of their grid without a reload.
func TestAMembersLinesFollowAReassignedOrderLive(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	s.a.WorkspaceRoles = ownOrdersRoles{orders: s.orders}
	member := s.onlineClerk("member")
	s.set(s.boss, s.orders, s.orderIDs[0], "assignee", member.ID)
	held := map[string]grid{s.lines: s.load(member, s.lines), s.orders: s.load(member, s.orders)}
	s.heard(member)

	for _, step := range []struct{ name, order, assignee string }{
		{"the member's order goes to the boss", s.orderIDs[0], s.boss.ID},
		{"another order comes to the member", s.orderIDs[1], member.ID},
	} {
		s.set(s.boss, s.orders, step.order, "assignee", step.assignee)
		s.apply(member, held, s.heard(member))
		for tableID, rows := range held {
			s.compare(step.name, member, tableID, rows, s.load(member, tableID))
		}
	}
}

// A customer's rollups over the orders count, for a member who sees only
// their own orders, the orders assigned to them, so an order's new assignee
// must reach the member's customers without a reload.
func TestAMembersRollupsFollowAReassignedOrderLive(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	s.a.WorkspaceRoles = ownOrdersRoles{orders: s.orders}
	member := s.onlineClerk("member")

	customers := s.table("Customers")
	customer := s.field(s.orders, "link", customers, "Customer", nil)
	back := s.linkBack(customers, s.orders)
	count := s.field(customers, "calculations", "", "Orders", rollupOver(s.orders, back, "", "COUNT"))
	spend := s.field(customers, "calculations", "", "Spend", rollupOver(s.orders, back, s.net, "SUM"))
	s.shown[customers] = []string{"name", count, spend}

	buyer := s.task(customers, "Customer 1")
	for _, order := range s.orderIDs {
		if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.orders, order, customer, []string{buyer}, nil, s.boss, false); appErr != nil {
			t.Fatalf("link %s to its customer: %v", order, appErr)
		}
	}

	s.set(s.boss, s.orders, s.orderIDs[0], "assignee", member.ID)
	held := map[string]grid{customers: s.load(member, customers), s.orders: s.load(member, s.orders)}
	s.heard(member)

	for _, step := range []struct{ name, order, assignee string }{
		{"another order comes to the member", s.orderIDs[1], member.ID},
		{"the member's first order goes to the boss", s.orderIDs[0], s.boss.ID},
	} {
		s.set(s.boss, s.orders, step.order, "assignee", step.assignee)
		s.apply(member, held, s.heard(member))
		for tableID, rows := range held {
			s.compare(step.name, member, tableID, rows, s.load(member, tableID))
		}
	}
}

// A product's rollups over the lines count, for a member whose lines follow
// their orders, the lines of the orders assigned to them, so an order's new
// assignee must reach the member's products without a reload.
func TestAMembersRollupsOverLinesFollowAReassignedOrderLive(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	s.a.WorkspaceRoles = ownOrdersRoles{orders: s.orders}
	member := s.onlineClerk("member")
	s.addProducts("Widget")

	s.set(s.boss, s.orders, s.orderIDs[0], "assignee", member.ID)
	held := map[string]grid{s.products: s.load(member, s.products), s.lines: s.load(member, s.lines), s.orders: s.load(member, s.orders)}
	s.heard(member)

	for _, step := range []struct{ name, order, assignee string }{
		{"another order comes to the member", s.orderIDs[1], member.ID},
		{"the member's first order goes to the boss", s.orderIDs[0], s.boss.ID},
	} {
		s.set(s.boss, s.orders, step.order, "assignee", step.assignee)
		s.apply(member, held, s.heard(member))
		for tableID, rows := range held {
			s.compare(step.name, member, tableID, rows, s.load(member, tableID))
		}
	}
}

// statusRoles shows the clerk only the orders in one status.
type statusRoles struct{ orders, status string }

func (r statusRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	if !slices.ContainsFunc(in.Roles, func(role model.ProjectWorkspaceRole) bool { return role.Name == "clerk" }) {
		return openAccess{}
	}

	return statusAccess{roles: r}
}

type statusAccess struct {
	openAccess
	roles statusRoles
}

func (s statusAccess) RowScopes(tableID string) []model.RowScope {
	if tableID != s.roles.orders {
		return nil
	}

	return []model.RowScope{{Conditions: []model.RowCondition{{Field: "status", RecordIDs: []string{s.roles.status}}}}}
}

// A member whose role shows the orders in one status sees an order come and
// go as its status changes, and a customer's rollups count only those orders,
// so both must follow the change without a reload.
func TestAMembersRowsAndRollupsFollowAFieldTheirRowRuleReadsLive(t *testing.T) {
	s := newRealtimeScene(t, 2, 0, false)

	var shown, other string
	statuses := linkedStatusTable(t, s.db, s.orders)
	if err := s.db.QueryRow("SELECT id FROM `" + statuses + "` ORDER BY name LIMIT 1").Scan(&shown); err != nil {
		t.Fatalf("status: %v", err)
	}

	if err := s.db.QueryRow("SELECT id FROM `" + statuses + "` ORDER BY name LIMIT 1 OFFSET 1").Scan(&other); err != nil {
		t.Fatalf("other status: %v", err)
	}

	s.a.WorkspaceRoles = statusRoles{orders: s.orders, status: shown}
	member := s.onlineClerk("member")

	customers := s.table("Customers")
	customer := s.field(s.orders, "link", customers, "Customer", nil)
	back := s.linkBack(customers, s.orders)
	count := s.field(customers, "calculations", "", "Orders", rollupOver(s.orders, back, "", "COUNT"))
	s.shown[customers] = []string{"name", count}

	buyer := s.task(customers, "Customer 1")
	for _, order := range s.orderIDs {
		if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.orders, order, customer, []string{buyer}, nil, s.boss, false); appErr != nil {
			t.Fatalf("link %s to its customer: %v", order, appErr)
		}

		s.set(s.boss, s.orders, order, "status", other)
	}

	s.set(s.boss, s.orders, s.orderIDs[0], "status", shown)
	held := map[string]grid{customers: s.load(member, customers), s.orders: s.load(member, s.orders)}
	s.heard(member)

	for _, step := range []struct{ name, order, status string }{
		{"another order comes into the member's status", s.orderIDs[1], shown},
		{"the member's first order leaves it", s.orderIDs[0], other},
	} {
		s.set(s.boss, s.orders, step.order, "status", step.status)
		s.apply(member, held, s.heard(member))
		for tableID, rows := range held {
			s.compare(step.name, member, tableID, rows, s.load(member, tableID))
		}
	}
}

// onlineClerk is another connected user with the clerk role.
func (s *realtimeScene) onlineClerk(name string) model.User {
	s.t.Helper()

	user := createRealUser(s.t, s.a, name, model.SystemUserRoleId)
	s.addMember(user, "clerk")

	hub := s.a.Server.NotificationHub
	s.clients[user.ID] = &Client{hub: hub, user: user.ID, send: make(chan []byte, 100000)}
	hub.clients[s.clients[user.ID]] = true

	return user
}

// Converting a table to lines changes which of its rows a member whose lines
// follow their orders sees, so their grid must follow it without a reload.
func TestAMembersGridFollowsATableConvertedToLines(t *testing.T) {
	s := newRealtimeScene(t, 2, 0, false)
	s.a.WorkspaceRoles = ownOrdersRoles{orders: s.orders}
	member := s.onlineClerk("member")
	s.set(s.boss, s.orders, s.orderIDs[0], "assignee", member.ID)

	ctx := context.Background()
	items := s.table("Items")
	order := s.field(items, "link", s.orders, "Order", nil)
	for i, orderID := range s.orderIDs {
		item := s.task(items, fmt.Sprintf("Item %d", i+1))
		if _, appErr := s.a.ChangeTaskLinks(ctx, s.ws, items, item, order, []string{orderID}, nil, s.boss, false); appErr != nil {
			t.Fatalf("link item %d: %v", i+1, appErr)
		}
	}

	held := map[string]grid{items: s.load(member, items)}
	s.heard(member)

	_, appErr := s.a.ConvertLines(ctx, s.ws, items, model.LinesConvertRequest{LinesOfTableID: s.orders, LinkField: order}, s.boss)
	if appErr != nil {
		t.Fatalf("convert lines: %v", appErr)
	}

	s.apply(member, held, s.heard(member))
	s.compare("the items became lines", member, items, held[items], s.load(member, items))
}

// A field the clerk's role shows shows him its value, even when it is worked
// out from the price his role hides, counting only the lines he may see.
func TestAClerkSeesWhatIsWorkedOutFromAFieldHisRoleHides(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)

	boss, clerk := s.load(s.boss, s.lines), s.load(s.clerk, s.lines)
	for id, row := range clerk {
		if _, sent := row[s.price]; sent {
			t.Errorf("the clerk was sent the hidden price of %v", row["name"])
		}

		for _, f := range []string{s.amount, s.doubled} {
			if got, want := fmt.Sprint(row[f]), fmt.Sprint(boss[id][f]); got != want || want == "" || want == "<nil>" {
				t.Errorf("the clerk's %v has %s = %s, the boss sees %s", row["name"], f, got, want)
			}
		}
	}

	first := s.orderIDs[0]
	bossOrders, clerkOrders := s.load(s.boss, s.orders), s.load(s.clerk, s.orders)
	for _, f := range []string{s.net, s.priced, s.perLine} {
		if got, want := fmt.Sprint(clerkOrders[first][f]), fmt.Sprint(bossOrders[first][f]); got != want || want == "" || want == "<nil>" {
			t.Errorf("the clerk's first order has %s = %s, the boss sees %s", f, got, want)
		}
	}

	footer, appErr := s.a.GetFilteredTableFooter(context.Background(), s.ws, s.lines, "", model.FilterPayload{}, s.clerk)
	if appErr != nil {
		t.Fatalf("footer: %v", appErr)
	}

	if _, sent := footer[s.price]; sent {
		t.Errorf("the clerk's footer totals the hidden price")
	}

	if got := fmt.Sprint(footer[s.amount]); got != "42" {
		t.Errorf("the clerk's footer of amounts is %s, want 42 for the 2 lines of the first order (2 x 10 + 2 x 11)", got)
	}

	open := s.open()
	s.set(s.boss, s.lines, s.lineIDs[0], s.price, "20")
	s.settle("boss prices a line the clerk sees", open)

	if got := fmt.Sprint(open[s.clerk.ID][s.lines][s.lineIDs[0]][s.amount]); got != "40" {
		t.Errorf("the clerk's live amount is %s, want 40", got)
	}
}

// A price the lines fetch from their product shows to a clerk who may see
// it, whether or not his role lets him read the products, and so do the
// amounts and the order's total worked out from it.
func TestAClerkSeesAPriceFetchedFromAProductWhetherOrNotHeSeesTheProducts(t *testing.T) {
	s := newRealtimeScene(t, 1, 2, false)
	products := s.addProducts("Widget", "Gadget")
	ctx := context.Background()

	if _, appErr := s.a.SetFieldSingleLink(ctx, s.ws, s.lines, s.productLink, true, true, s.boss); appErr != nil {
		t.Fatalf("one product a line: %v", appErr)
	}

	unit := s.field(s.lines, "decimal", "", "Unit", nil)
	worth := s.field(s.lines, "calculations", "", "Worth", &model.FormulaSpec{Type: "expression", Source: "[" + s.qty + "] * [" + unit + "]"})
	total := s.field(s.orders, "decimal", "", "Total", nil)

	if _, appErr := s.a.SaveTableRules(ctx, s.ws, s.lines, model.TableRules{FetchFrom: []model.TableFetchRule{
		{Field: unit, LinkField: s.productLink, Col: s.listPrice},
	}}, s.boss); appErr != nil {
		t.Fatalf("fetch rule: %v", appErr)
	}

	if _, appErr := s.a.SaveTableRules(ctx, s.ws, s.orders, model.TableRules{Totals: []model.TableTotalRule{
		{TargetField: s.net, LinesTableID: s.lines, SourceField: s.amount, Op: "SUM"},
		{TargetField: total, LinesTableID: s.lines, SourceField: worth, Op: "SUM"},
	}}, s.boss); appErr != nil {
		t.Fatalf("totals: %v", appErr)
	}

	s.shown[s.lines] = append(s.shown[s.lines], unit, worth)
	s.shown[s.orders] = append(s.shown[s.orders], total)
	s.set(s.boss, s.products, products[0], s.listPrice, "5")
	s.set(s.boss, s.products, products[1], s.listPrice, "6")

	roles := s.a.WorkspaceRoles.(*limitedRoles)
	for i, hide := range []string{"", s.products} {
		roles.granted = []string{s.orders, s.lines}
		if hide == "" {
			roles.granted = append(roles.granted, s.products)
		}

		from, to := products[i], products[1-i]
		price, want := []string{"6.00", "5.00"}[i], []string{"24", "20"}[i]
		open := s.open()

		for _, line := range s.lineIDs {
			if _, appErr := s.a.ChangeTaskLinks(ctx, s.ws, s.lines, line, s.productLink, []string{to}, []string{from}, s.boss, false); appErr != nil {
				t.Fatalf("relink %s: %v", line, appErr)
			}
		}

		s.settle("boss gives the lines another product", open)

		for _, row := range open[s.clerk.ID][s.lines] {
			if fmt.Sprint(row[unit]) != price || fmt.Sprint(row[worth]) == "" {
				t.Errorf("products hidden %v: the clerk's %v has unit %v and worth %v, want unit %s", hide != "", row["name"], row[unit], row[worth], price)
			}
		}

		if got := fmt.Sprint(open[s.clerk.ID][s.orders][s.orderIDs[0]][total]); got != want+".00" && got != want {
			t.Errorf("products hidden %v: the clerk's order total is %s, want %s", hide != "", got, want)
		}

		_, appErr := s.a.GetFilteredTableData(ctx, s.ws, s.products, "", model.FilterPayload{Limit: 10}, s.clerk, false)
		if hide != "" && appErr == nil {
			t.Errorf("the clerk read the products his role hides")
		}
	}
}
