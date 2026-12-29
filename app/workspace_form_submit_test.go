// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

type fakeFormSubmitStore struct {
	*fakeFormStore
	tableWorkspace    map[string]string
	options           []string
	members           []string
	createErr         error
	tableGone         bool
	created           []model.FormTask
	recorded          []model.WorkspaceFormSubmission
	submissions       []model.WorkspaceFormSubmission
	rows              []map[string]any
	submissionsFilter model.FormSubmissionsFilter
	meta              *model.TableHeaderMeta
	linkedRows        int
	linkedLimit       int
	linkedOffset      int
	linkedByName      bool
	linkedAccess      model.SQLFilter
	privateView       bool
	viewShares        []string
	columns           []*sql.ColumnType
	mainViewErr       error
}

func (f *fakeFormSubmitStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	found := map[string]bool{}
	for _, id := range ids {
		found[id] = true
	}

	return found, nil
}

func (f *fakeFormSubmitStore) GetViewVisibility(context.Context, string) (bool, string, error) {
	return !f.privateView, "creator", nil
}

func (f *fakeFormSubmitStore) GetViewSharedUserIDs(string) ([]string, error) {
	return f.viewShares, nil
}

func (f *fakeFormSubmitStore) IsMember(_, userID string) (bool, error) {
	return userID != outsider.ID, nil
}

// GetUserByUserID gives the submitter and the members the built-in user
// role, which may create rows.
func (f *fakeFormSubmitStore) GetUserByUserID(userID, workspaceID string) (*model.WorkspaceMember, error) {
	if userID == submitter.ID || slices.Contains(f.members, userID) {
		return &model.WorkspaceMember{Role: model.ProjectWorkspaceUserRoleID}, nil
	}

	return f.fakeFormStore.GetUserByUserID(userID, workspaceID)
}

func (f *fakeFormSubmitStore) GetRoleNamesForUsers(_ context.Context, workspaceID string, userIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, id := range userIDs {
		if m, _ := f.GetUserByUserID(id, workspaceID); m != nil {
			out[id] = []string{m.Role}
		}
	}
	return out, nil
}

func (f *fakeFormSubmitStore) GetFormByToken(_ context.Context, token string) (*model.WorkspaceFormWithFields, error) {
	for _, form := range f.forms {
		if form.PublicToken == token && form.Active {
			stored := *form
			return &stored, nil
		}
	}

	return nil, nil
}

func (f *fakeFormSubmitStore) GetSingleSelectOptions(_ context.Context, _ string, ids []string) (map[string]*model.TaskOrderField, error) {
	options := map[string]*model.TaskOrderField{}
	for _, id := range ids {
		if slices.Contains(f.options, id) {
			options[id] = &model.TaskOrderField{ID: id}
		}
	}

	return options, nil
}

func (f *fakeFormSubmitStore) GetMemberUserIDs(_ context.Context, _ string, userIDs []string) ([]string, error) {
	var found []string
	for _, id := range userIDs {
		if slices.Contains(f.members, id) {
			found = append(found, id)
		}
	}

	return found, nil
}

func (f *fakeFormSubmitStore) GetLinkableTables(context.Context, string, string) ([]model.FormLinkTable, error) {
	return []model.FormLinkTable{{ID: tbl2, Name: "t2"}, {ID: "table-4", Name: "t4"}}, nil
}

func (f *fakeFormSubmitStore) GetLinkedRecordsByName(ctx context.Context, tableName, search string, ids []string, limit, offset int, access model.SQLFilter) ([]map[string]any, error) {
	f.linkedByName = true
	return f.GetLinkedRecordsLite(ctx, tableName, search, ids, limit, offset, access)
}

func (f *fakeFormSubmitStore) GetLinkedRecordsLite(_ context.Context, _, _ string, _ []string, limit, offset int, access model.SQLFilter) ([]map[string]any, error) {
	f.linkedLimit = limit
	f.linkedOffset = offset
	f.linkedAccess = access

	rows := []map[string]any{}
	for i := range min(f.linkedRows, limit) {
		rows = append(rows, map[string]any{"id": fmt.Sprintf("row-%d", i+1), "name": "Acme", "color": "#dc2626"})
	}

	return rows, nil
}

func (f *fakeFormSubmitStore) IsTableSingleSelect(string) (bool, error) {
	return false, nil
}

func (f *fakeFormSubmitStore) CreateFormTask(_ context.Context, _, _ string, task model.FormTask, submission model.WorkspaceFormSubmission) (map[string]any, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}

	if f.tableGone {
		return nil, nil
	}

	f.created = append(f.created, task)
	f.recorded = append(f.recorded, submission)
	return map[string]any{"id": task.ID}, nil
}

func (f *fakeFormSubmitStore) GetFormSubmissions(_ context.Context, _ string, filter model.FormSubmissionsFilter, limit, offset int) ([]model.WorkspaceFormSubmission, error) {
	f.submissionsFilter = filter
	page := f.submissions[min(offset, len(f.submissions)):]

	return slices.Clone(page[:min(limit, len(page))]), nil
}

func (f *fakeFormSubmitStore) CountFormSubmissions(context.Context, string, model.FormSubmissionsFilter) (int, error) {
	return len(f.submissions), nil
}

func (f *fakeFormSubmitStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return f.columns, nil
}

func (f *fakeFormSubmitStore) GetTasksByIDs(_ context.Context, _ string, ids []string, _ model.SQLFilter) ([]map[string]any, error) {
	var found []map[string]any
	for _, row := range f.rows {
		if slices.Contains(ids, row["id"].(string)) {
			found = append(found, row)
		}
	}

	return found, nil
}

func (f *fakeFormSubmitStore) GetMembers(string) ([]model.WorkspaceMember, error) {
	members := make([]model.WorkspaceMember, 0, len(f.members))
	for _, id := range f.members {
		members = append(members, model.WorkspaceMember{UserID: id})
	}

	return members, nil
}

func (f *fakeFormSubmitStore) GetTableWorkspaceID(_ context.Context, tableID string) (string, error) {
	return f.tableWorkspace[tableID], nil
}

// The live update after a submission reads the new row back; the tests stop
// it there.
func (f *fakeFormSubmitStore) GetTableMeta(string) (string, bool, error) {
	return "", false, errors.New("not faked")
}

type fakeFormUserStore struct {
	store.UserStore
	users []model.User
	reads int
}

func (f *fakeFormUserStore) GetByIDs(ids []string) ([]model.User, error) {
	f.reads++

	var found []model.User
	for _, u := range f.users {
		if slices.Contains(ids, u.ID) {
			found = append(found, u)
		}
	}

	return found, nil
}

func (f *fakeFormUserStore) Get(id string) (*model.User, error) {
	for _, u := range f.users {
		if u.ID == id {
			return &u, nil
		}
	}

	return nil, nil
}

type fakeFormActivityStore struct {
	store.ActivityStore
	actions []string
}

func (f *fakeFormActivityStore) Create(userID, _, action, _, _, _ string) error {
	f.actions = append(f.actions, userID+" "+action)
	return nil
}

// Create fails, so no notification is pushed to a hub the tests do not have.
type fakeFormNotificationStore struct {
	store.NotificationStore
	sent []string
}

func (f *fakeFormNotificationStore) Create(sender model.User, receiver, _, notificationType, _ string, _ map[string]any) (*model.NotificationMessage, error) {
	f.sent = append(f.sent, sender.ID+" "+notificationType+" "+receiver)
	return nil, errors.New("not pushed")
}

type fakeFormAuthCounter struct {
	store.AuthStore
	counts map[string]int64
}

func (f *fakeFormAuthCounter) Incr(key string, _ time.Duration) (int64, error) {
	f.counts[key]++
	return f.counts[key], nil
}

// noCreateRoles stand in for enterprise roles that show every table but let
// no one create rows.
type noCreateRoles struct{}

func (noCreateRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess {
	return noCreateAccess{}
}

type noCreateAccess struct{ openAccess }

func (noCreateAccess) CanPerformRowAction(_, _, _ string) bool { return false }

var submitter = &model.User{ID: "submitter", Role: model.SystemUserRoleId}

var outsider = &model.User{ID: "outsider", Role: model.SystemUserRoleId}

func submitApp(fields ...model.WorkspaceFormField) (*App, *fakeFormSubmitStore, *fakeFormUserStore) {
	a, forms := formApp(workspaceAdminAccess(), true)
	forms.forms["form-1"].Fields = fields
	forms.roles = append(forms.roles, *model.MakeDefaultProjectWorkspaceRoles()[model.ProjectWorkspaceUserRoleID])

	ws := &fakeFormSubmitStore{
		fakeFormStore:  forms,
		tableWorkspace: map[string]string{tbl1: wsID, tbl2: wsID, "table-3": "workspace-2"},
		members:        []string{"member-1", "member-2"},
		linkedRows:     1,
	}
	users := &fakeFormUserStore{users: []model.User{
		{ID: "member-1", Name: "Anna", LastName: "Ozola", Email: "anna@example.com", Photo: "p1"},
		{ID: "member-2", Name: "Jānis", LastName: "Bērziņš", Email: "janis@example.com"},
		{ID: "submitter", Name: "Sam", LastName: "Smith", Email: "sam@example.com"},
	}}

	a.Store.Workspace = ws
	a.Store.User = users
	a.Store.Auth = &fakeFormAuthCounter{counts: map[string]int64{}}
	a.Store.Activity = &fakeFormActivityStore{}
	a.Store.Notifications = &fakeFormNotificationStore{}
	a.Store.Roles = fakeArchiveRoleStore{permissions: []string{model.ProjectSectionPermissions.PermissionViewProjects.Id}}
	return a, ws, users
}

func submit(a *App, user *model.User, values ...model.FormValue) (string, *model.AppError) {
	return a.SubmitForm(context.Background(), "token-1", model.FormSubmitRequest{Fields: values}, user)
}

func formTextField(name string, required bool) model.WorkspaceFormField {
	return model.WorkspaceFormField{HeaderName: name, FieldType: "text", Visible: true, Required: required}
}

func TestSubmitFormNeedsALoggedInUser(t *testing.T) {
	a, ws, _ := submitApp(formTextField("name", false))

	_, appErr := submit(a, nil, model.FormValue{Name: "name", Value: "Order"})
	if appErr == nil || appErr.Status != http.StatusUnauthorized {
		t.Fatalf("want 401, got %v", appErr)
	}
	if len(ws.created) != 0 {
		t.Errorf("created %d rows, want none", len(ws.created))
	}
}

func TestSubmitFormRequiredFieldMissing(t *testing.T) {
	a, ws, _ := submitApp(formTextField("amount", true))

	_, appErr := submit(a, submitter, model.FormValue{Name: "amount", Value: ""})
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("want 400, got %v", appErr)
	}
	if len(ws.created) != 0 {
		t.Errorf("created %d rows, want none", len(ws.created))
	}
}

func TestSubmitFormRefusesOnlySpacesForARequiredField(t *testing.T) {
	a, ws, _ := submitApp(formTextField("amount", true))

	_, appErr := submit(a, submitter, model.FormValue{Name: "amount", Value: "   "})
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("want 400, got %v", appErr)
	}
	if len(ws.created) != 0 {
		t.Errorf("created %d rows, want none", len(ws.created))
	}
}

func TestSubmitFormStoresTheRowWithItsSubmitter(t *testing.T) {
	a, ws, _ := submitApp(formTextField("amount", true))

	taskID, appErr := submit(a, submitter, model.FormValue{Name: "amount", Value: "42"})
	if appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}

	if len(ws.created) != 1 {
		t.Fatalf("created %d rows, want 1", len(ws.created))
	}

	task := ws.created[0]
	if task.Values["amount"] != "42" || task.CreatedBy != submitter.ID || task.CreatedAt == 0 || taskID != task.ID {
		t.Errorf("created %+v answering %v, want amount 42 created now by %s", task, taskID, submitter.ID)
	}

	recorded := ws.recorded[0]
	if recorded.FormID != "form-1" || recorded.TaskID != task.ID || recorded.SubmittedBy != submitter.ID {
		t.Errorf("recorded %+v, want form-1's submission of %s by %s", recorded, task.ID, submitter.ID)
	}
}

func TestSubmitFormAnswersWithTheSavedRowWhenTheAnnouncementFails(t *testing.T) {
	a, ws, _ := submitApp(formTextField("amount", true))
	ws.mainViewErr = errors.New("database gone")

	taskID, appErr := submit(a, submitter, model.FormValue{Name: "amount", Value: "42"})
	if appErr != nil {
		t.Fatalf("SubmitForm: %v, want the saved row's id as the row exists", appErr)
	}

	if len(ws.created) != 1 || taskID != ws.created[0].ID {
		t.Errorf("answered %q with %d rows created, want the id of the one saved row", taskID, len(ws.created))
	}
}

func TestSubmitFormHiddenRequiredFieldNotEnforced(t *testing.T) {
	hidden := formTextField("internal_notes", true)
	hidden.Visible = false
	a, ws, _ := submitApp(formTextField("name", false), hidden)

	if _, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"}); appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}
	if len(ws.created) != 1 {
		t.Errorf("created %d rows, want 1", len(ws.created))
	}
}

func TestSubmitFormKeepsOnlyTheFormsVisibleFields(t *testing.T) {
	hidden := formTextField("internal_notes", false)
	hidden.Visible = false
	a, ws, _ := submitApp(formTextField("name", false), hidden, formTextField("created_by", false))

	_, appErr := submit(a, submitter,
		model.FormValue{Name: "name", Value: "Order"},
		model.FormValue{Name: "internal_notes", Value: "set by the client"},
		model.FormValue{Name: "created_by", Value: "someone-else"},
		model.FormValue{Name: "secret", Value: "not on the form"},
	)
	if appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}

	values := ws.created[0].Values
	if len(values) != 1 || values["name"] != "Order" {
		t.Errorf("stored %v, want only the name", values)
	}
}

func TestSubmitFormHoneypotIsSilentlyDropped(t *testing.T) {
	a, ws, _ := submitApp(formTextField("name", false))

	request := model.FormSubmitRequest{Fields: []model.FormValue{{Name: "name", Value: "Spam"}}, Honeypot: "http://spam.example"}
	taskID, appErr := a.SubmitForm(context.Background(), "token-1", request, submitter)
	if appErr != nil || taskID == "" {
		t.Fatalf("want a silent drop answered like a submission, got %q, %v", taskID, appErr)
	}
	if len(ws.created) != 0 {
		t.Errorf("created %d rows, want none", len(ws.created))
	}
}

func TestSubmitFormIsRateLimited(t *testing.T) {
	a, _, _ := submitApp(formTextField("name", false))

	var appErr *model.AppError
	for range 121 {
		_, appErr = submit(a, submitter, model.FormValue{Name: "name", Value: "Order"})
	}

	if appErr == nil || appErr.Status != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %v", appErr)
	}
}

func TestSubmitFormRateLimitIsPerUser(t *testing.T) {
	a, _, _ := submitApp(formTextField("name", false))

	for range 120 {
		if _, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"}); appErr != nil {
			t.Fatalf("SubmitForm: %v", appErr)
		}
	}

	other := &model.User{ID: "member-1", Role: model.SystemUserRoleId}
	if _, appErr := submit(a, other, model.FormValue{Name: "name", Value: "Order"}); appErr != nil {
		t.Fatalf("another user from the same address: want accepted, got %v", appErr)
	}
}

func TestSubmitFormRecordsAndAnnouncesTheRowAsTheGridDoes(t *testing.T) {
	assignee := model.WorkspaceFormField{HeaderName: "assignee", FieldType: "default_assignee", Visible: true}
	a, _, _ := submitApp(formTextField("name", false), assignee)

	_, appErr := submit(a, submitter,
		model.FormValue{Name: "name", Value: "Order"},
		model.FormValue{Name: "assignee", Value: "member-1"},
	)
	if appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}

	activity := a.Store.Activity.(*fakeFormActivityStore).actions
	wantActivity := []string{"submitter " + model.ActivityTaskCreated, "submitter " + model.ActivityTaskAssigned}
	if !slices.Equal(activity, wantActivity) {
		t.Errorf("recorded %v, want %v", activity, wantActivity)
	}

	sent := a.Store.Notifications.(*fakeFormNotificationStore).sent
	slices.Sort(sent)
	wantSent := []string{
		"submitter " + model.NOTIFICATION_PROJECT_TASK_ASSIGNED + " member-1",
		"submitter " + model.NOTIFICATION_PROJECT_TASK_CREATED + " member-1",
		"submitter " + model.NOTIFICATION_PROJECT_TASK_CREATED + " member-2",
	}
	if !slices.Equal(sent, wantSent) {
		t.Errorf("notified %v, want %v", sent, wantSent)
	}
}

func TestSubmitFormDates(t *testing.T) {
	dateField := func(name string) model.WorkspaceFormField {
		return model.WorkspaceFormField{HeaderName: name, FieldType: "default_date", Visible: true}
	}

	cases := []struct {
		name       string
		start, due string
		wantStatus int
		wantStart  any
	}{
		{"a day", "2026-03-04", "", 0, "2026-03-04"},
		{"a moment", "2026-03-04T22:00:00.000Z", "", 0, "2026-03-04"},
		{"empty", "", "", 0, nil},
		{"not a date", "next week", "", http.StatusBadRequest, nil},
		{"start after due", "2026-03-05", "2026-03-04", http.StatusBadRequest, nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws, _ := submitApp(dateField("start_date"), dateField("due_date"))

			_, appErr := submit(a, submitter,
				model.FormValue{Name: "start_date", Value: c.start},
				model.FormValue{Name: "due_date", Value: c.due},
			)
			if c.wantStatus != 0 {
				if appErr == nil || appErr.Status != c.wantStatus {
					t.Fatalf("want %d, got %v", c.wantStatus, appErr)
				}
				return
			}

			if appErr != nil {
				t.Fatalf("SubmitForm: %v", appErr)
			}
			if got := ws.created[0].Values["start_date"]; got != c.wantStart {
				t.Errorf("stored start %v, want %v", got, c.wantStart)
			}
		})
	}
}

func TestSubmitFormLinksAndOptions(t *testing.T) {
	a, ws, _ := submitApp(
		model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true, Required: true},
		model.WorkspaceFormField{HeaderName: "status", FieldType: "status", LinkedID: "status-options", SingleSelect: true, Visible: true},
	)
	ws.options = []string{"open"}

	_, appErr := submit(a, submitter,
		model.FormValue{Name: "customers", Value: "row-1, row-2"},
		model.FormValue{Name: "status", Value: "open"},
	)
	if appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}

	task := ws.created[0]
	if !slices.Equal(task.Links["customers"], []string{"row-1", "row-2"}) || task.Selects["status"] != "open" || task.Values["status"] != "open" {
		t.Errorf("created %+v, want two customers and status open", task)
	}
}

func TestSubmitFormRefusesUnknownChoices(t *testing.T) {
	cases := []struct {
		name  string
		field model.WorkspaceFormField
		value any
	}{
		{"an option not on the field", model.WorkspaceFormField{HeaderName: "status", FieldType: "status", LinkedID: "status-options", SingleSelect: true, Visible: true}, "gone"},
		{"an assignee outside the workspace", model.WorkspaceFormField{HeaderName: "assignee", FieldType: "default_assignee", Visible: true}, "stranger"},
		{"a link id that is not one", model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", Visible: true}, "row-1,' OR 1=1"},
		{"a value that is not plain", formTextField("name", false), map[string]any{"id": "x"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws, _ := submitApp(c.field)

			_, appErr := submit(a, submitter, model.FormValue{Name: c.field.HeaderName, Value: c.value})
			if appErr == nil || appErr.Status != http.StatusBadRequest {
				t.Fatalf("want 400, got %v", appErr)
			}
			if len(ws.created) != 0 {
				t.Errorf("created %d rows, want none", len(ws.created))
			}
		})
	}
}

func TestSubmitFormStoreOutcomes(t *testing.T) {
	cases := []struct {
		name       string
		createErr  error
		tableGone  bool
		wantStatus int
	}{
		{"table gone", nil, true, http.StatusNotFound},
		{"linked row gone", model.ErrLinkTargetMissing, false, http.StatusBadRequest},
		{"a value the column cannot hold", model.ErrValueRejected, false, http.StatusBadRequest},
		{"write failed after the insert", errors.New("kanban sync failed"), false, http.StatusInternalServerError},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws, _ := submitApp(formTextField("name", false))
			ws.createErr = c.createErr
			ws.tableGone = c.tableGone

			_, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"})
			if appErr == nil || appErr.Status != c.wantStatus {
				t.Fatalf("want %d, got %v", c.wantStatus, appErr)
			}
		})
	}
}

func TestPublicFormNeedsALoggedInUser(t *testing.T) {
	a, _, _ := submitApp(formTextField("name", false))

	_, appErr := a.GetPublicForm(context.Background(), "token-1", nil)
	if appErr == nil || appErr.Status != http.StatusUnauthorized {
		t.Fatalf("want 401, got %v", appErr)
	}
}

func TestPublicFormUnknownOrInactiveIsNotFound(t *testing.T) {
	a, ws, _ := submitApp(formTextField("name", false))
	ws.forms["form-1"].Active = false

	for _, token := range []string{"token-1", "missing"} {
		_, appErr := a.GetPublicForm(context.Background(), token, submitter)
		if appErr == nil || appErr.Status != http.StatusNotFound {
			t.Errorf("%s: want 404, got %v", token, appErr)
		}
	}
}

func TestPublicFormSendsNoMemberList(t *testing.T) {
	a, _, users := submitApp(model.WorkspaceFormField{HeaderName: "assignee", FieldType: "default_assignee", Visible: true})

	form, appErr := a.GetPublicForm(context.Background(), "token-1", submitter)
	if appErr != nil {
		t.Fatalf("GetPublicForm: %v", appErr)
	}

	if users.reads != 0 {
		t.Errorf("read users %d times, want none: the person picker searches members itself", users.reads)
	}
	if len(form.LinkTables) != 0 {
		t.Errorf("link tables %+v, want none without a master link field", form.LinkTables)
	}
}

func TestPublicLinkedItemsOnlyForTheFormsFields(t *testing.T) {
	a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true})

	_, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", "table-3", "", 1, 10, submitter)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("another table: want 404, got %v", appErr)
	}

	items, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", tbl2, "", 1, 500, submitter)
	if appErr != nil {
		t.Fatalf("GetPublicLinkedItems: %v", appErr)
	}
	if want := (model.FormLinkedItem{ID: "row-1", Name: "Acme", Color: "#dc2626"}); len(items.Items) == 1 && items.Items[0] != want {
		t.Errorf("item %+v, want %+v", items.Items[0], want)
	}
	if !ws.linkedByName {
		t.Error("listed the rows newest first, want them by name as an app's picker lists them")
	}
	if ws.linkedLimit != 51 || len(items.Items) != 1 || items.HasMore {
		t.Errorf("asked the store for %d, answered %+v, want a page of at most 50 and one more to tell if there are more", ws.linkedLimit, items)
	}
}

func TestPublicLinkedItemsSaysWhetherMoreFollow(t *testing.T) {
	a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true})
	ws.linkedRows = 25

	items, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", tbl2, "", 2, 10, submitter)
	if appErr != nil {
		t.Fatalf("GetPublicLinkedItems: %v", appErr)
	}
	if ws.linkedOffset != 10 || len(items.Items) != 10 || !items.HasMore || items.Items[0] != (model.FormLinkedItem{ID: "row-1", Name: "Acme", Color: "#dc2626"}) {
		t.Errorf("read from %d, answered %+v; want the second page of 10 with more to follow", ws.linkedOffset, items)
	}
}

func TestPublicLinkedItemsOfATableTheUserCannotReadAreNotFound(t *testing.T) {
	a, _, _ := submitApp(model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true})
	a.WorkspaceRoles = formRoles{hiddenTable: tbl2}

	_, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", tbl2, "", 1, 10, submitter)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %v", appErr)
	}
}

func TestPublicLinkedItemsListOnlyTheUsersOwnTasksWhereTheySeeNoOthers(t *testing.T) {
	a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true})
	a.WorkspaceRoles = assignedOnlyRoles{tables: map[string]bool{tbl2: true}}

	if _, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", tbl2, "", 1, 10, submitter); appErr != nil {
		t.Fatalf("GetPublicLinkedItems: %v", appErr)
	}
	if len(ws.linkedAccess.Args) != 1 || ws.linkedAccess.Args[0] != submitter.ID {
		t.Errorf("filtered by %+v, want the submitter's own tasks", ws.linkedAccess)
	}
}

func TestPublicLinkedItemsOfAStatusAreItsOptionsNotTheFormsTable(t *testing.T) {
	a, _, _ := submitApp(model.WorkspaceFormField{HeaderName: "status", FieldType: "status", LinkedID: "status-options", SingleSelect: true, ParentTableID: tbl1, Visible: true})

	if _, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", "status-options", "", 1, 10, submitter); appErr != nil {
		t.Errorf("the status options: %v", appErr)
	}

	if _, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", tbl1, "", 1, 10, submitter); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("the form's own table: want 404, got %v", appErr)
	}
}

// The picker lists no options or rows for a field the role hides, though
// the form shows it to others.
func TestPublicLinkedItemsOfAFieldTheRoleHidesAreNotFound(t *testing.T) {
	a, _, _ := submitApp(
		model.WorkspaceFormField{HeaderName: "status", FieldType: "status", LinkedID: "status-options", SingleSelect: true, ParentTableID: tbl1, Visible: true},
		model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true},
	)
	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"status": model.FieldAccessHidden, "customers": model.FieldAccessHidden}}}

	for _, table := range []string{"status-options", tbl2} {
		if _, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", table, "", 1, 10, submitter); appErr == nil || appErr.Status != http.StatusNotFound {
			t.Errorf("%s: want 404, got %v", table, appErr)
		}
	}

	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"status": model.FieldAccessReadOnly}}}
	if _, appErr := a.GetPublicLinkedItems(context.Background(), "token-1", "status-options", "", 1, 10, submitter); appErr != nil {
		t.Errorf("the options of a field the role lets them read: %v", appErr)
	}
}

func TestFormSubmissionsNamesTheSubmitters(t *testing.T) {
	a, ws, users := submitApp()
	ws.submissions = []model.WorkspaceFormSubmission{
		{ID: "s1", FormID: "form-1", TaskID: "task-1", SubmittedBy: "member-1"},
		{ID: "s2", FormID: "form-1", TaskID: "task-2", SubmittedBy: "member-1"},
		{ID: "s3", FormID: "form-1", TaskID: "task-3", SubmittedBy: "submitter"},
	}

	page, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, workspaceAdmin)
	if appErr != nil {
		t.Fatalf("GetFormSubmissions: %v", appErr)
	}

	submissions := page.Items
	if users.reads != 1 {
		t.Errorf("read users %d times, want once", users.reads)
	}
	if submissions[0].SubmitterInfo == nil || submissions[0].SubmitterInfo.Name != "Anna" ||
		submissions[2].SubmitterInfo == nil || submissions[2].SubmitterInfo.Name != "Sam" {
		t.Errorf("submissions %+v, want each submitter named", submissions)
	}
}

func TestFormSubmissionsLeaveOutRowsAnAssignedOnlyUserDoesNotSee(t *testing.T) {
	a, ws, _ := submitApp()
	a.WorkspaceRoles = assignedOnlyRoles{tables: map[string]bool{tbl1: true}}

	if _, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{From: 5}, 1, workspaceAdmin); appErr != nil {
		t.Fatalf("GetFormSubmissions: %v", appErr)
	}

	access := ws.submissionsFilter.Access
	if ws.submissionsFilter.From != 5 || ws.submissionsFilter.TableName != "tbl_"+tbl1 || len(access.Args) != 1 || access.Args[0] != workspaceAdmin.ID {
		t.Errorf("filtered by %+v, want the user's own tasks", ws.submissionsFilter)
	}
}

func TestFormSubmissionsCarryTheRowsTheUserMaySee(t *testing.T) {
	a, ws, _ := submitApp()
	ws.submissions = []model.WorkspaceFormSubmission{
		{ID: "s1", FormID: "form-1", TaskID: "task-1"},
		{ID: "s2", FormID: "form-1", TaskID: "task-gone"},
	}
	ws.rows = []map[string]any{{"id": "task-1", "name": "Order"}}

	page, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, workspaceAdmin)
	if appErr != nil {
		t.Fatalf("GetFormSubmissions: %v", appErr)
	}

	if got := page.Items[0].Row; got["name"] != "Order" {
		t.Errorf("first row %v, want the row it made", got)
	}
	if got := page.Items[1].Row; got != nil {
		t.Errorf("second row %v, want none for a row the user cannot see", got)
	}
}

func TestFormSubmissionsArePaged(t *testing.T) {
	a, ws, _ := submitApp()
	for i := range submissionsPageSize + 5 {
		ws.submissions = append(ws.submissions, model.WorkspaceFormSubmission{ID: fmt.Sprintf("s%d", i), FormID: "form-1"})
	}

	first, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, workspaceAdmin)
	if appErr != nil {
		t.Fatalf("first page: %v", appErr)
	}
	if len(first.Items) != submissionsPageSize || first.Total != submissionsPageSize+5 {
		t.Errorf("first page has %d of %d; want a full page of all %d", len(first.Items), first.Total, submissionsPageSize+5)
	}

	second, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 2, workspaceAdmin)
	if appErr != nil {
		t.Fatalf("second page: %v", appErr)
	}
	if len(second.Items) != 5 || second.Items[0].ID != fmt.Sprintf("s%d", submissionsPageSize) {
		t.Errorf("second page %+v, want the last 5", second)
	}
}

func TestFormSubmissionsAreOpenToWhoManagesTheTablesViews(t *testing.T) {
	a, ws, _ := submitApp()
	ws.fakeAccessWorkspaceStore = perTableViewManager(tbl1)
	a.WorkspaceRoles = formRoles{}

	if _, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, accessUser()); appErr != nil {
		t.Fatalf("GetFormSubmissions: %v", appErr)
	}
}

func TestFormSubmissionsAreOpenToAViewerOfFormsAndGrids(t *testing.T) {
	a, ws, _ := submitApp()
	ws.fakeAccessWorkspaceStore = memberWithPermissions(model.PermissionViewForm, model.PermissionViewGrid)
	a.WorkspaceRoles = formRoles{}

	if _, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, accessUser()); appErr != nil {
		t.Fatalf("GetFormSubmissions: %v", appErr)
	}
}

func TestFormSubmissionsRefuseAViewerWithoutTheGrid(t *testing.T) {
	a, ws, _ := submitApp()
	ws.fakeAccessWorkspaceStore = memberWithPermissions(model.PermissionViewForm)
	a.WorkspaceRoles = formRoles{}

	_, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, accessUser())
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}
}

func TestFormSubmissionsCarryTheFormsFieldsAndLink(t *testing.T) {
	a, _, _ := submitApp(model.WorkspaceFormField{HeaderName: "budget", FieldType: "number", Visible: true})

	page, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, workspaceAdmin)
	if appErr != nil {
		t.Fatalf("GetFormSubmissions: %v", appErr)
	}
	if page.PublicToken == "" || !slices.ContainsFunc(page.Fields, func(f model.WorkspaceFormField) bool { return f.HeaderName == "budget" }) {
		t.Errorf("page %+v, want the form's link and fields", page)
	}
}

func TestFormSubmissionsRefusesAMemberWhoCannotChangeViews(t *testing.T) {
	a, ws, _ := submitApp()
	ws.fakeAccessWorkspaceStore = memberWithoutViewPermissions()
	a.WorkspaceRoles = formRoles{}

	_, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, accessUser())
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}
}

func TestFormSubmissionsOfAnotherTableIsNotFound(t *testing.T) {
	places := map[string][2]string{
		"another workspace": {"workspace-2", "table-3"},
		"another table":     {wsID, tbl2},
	}

	for name, place := range places {
		t.Run(name, func(t *testing.T) {
			a, ws, _ := submitApp()
			ws.onlyMember = ""

			_, appErr := a.GetFormSubmissions(context.Background(), place[0], place[1], "form-1", model.FormSubmissionsFilter{}, 1, workspaceAdmin)
			if appErr == nil || appErr.Status != http.StatusNotFound {
				t.Fatalf("want 404, got %v", appErr)
			}
		})
	}
}

func TestPublicFormIsOnlyForWorkspaceMembers(t *testing.T) {
	a, ws, _ := submitApp(formTextField("name", false))

	if _, appErr := a.GetPublicForm(context.Background(), "token-1", outsider); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("open: want 403, got %v", appErr)
	}

	if _, appErr := submit(a, outsider, model.FormValue{Name: "name", Value: "Order"}); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("submit: want 403, got %v", appErr)
	}

	if len(ws.created) != 0 {
		t.Errorf("created %d rows, want none", len(ws.created))
	}
}

func TestPublicFormFollowsTheViewsVisibility(t *testing.T) {
	cases := []struct {
		name       string
		shares     []string
		wantStatus int
	}{
		{"a private view not shared with the user", []string{"member-1"}, http.StatusNotFound},
		{"a private view shared with the user", []string{submitter.ID}, 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws, _ := submitApp(formTextField("name", false))
			ws.privateView = true
			ws.viewShares = c.shares

			_, openErr := a.GetPublicForm(context.Background(), "token-1", submitter)
			_, submitErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"})

			for what, appErr := range map[string]*model.AppError{"open": openErr, "submit": submitErr} {
				if c.wantStatus == 0 && appErr != nil {
					t.Errorf("%s: %v", what, appErr)
				}
				if c.wantStatus != 0 && (appErr == nil || appErr.Status != c.wantStatus) {
					t.Errorf("%s: want %d, got %v", what, c.wantStatus, appErr)
				}
			}
		})
	}
}

func TestPublicFormOnATableTheUserCannotReadIsForbidden(t *testing.T) {
	a, ws, _ := submitApp(formTextField("name", false))
	a.WorkspaceRoles = formRoles{hiddenTable: tbl1}

	if _, appErr := a.GetPublicForm(context.Background(), "token-1", submitter); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("open: want 403, got %v", appErr)
	}

	if _, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"}); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("submit: want 403, got %v", appErr)
	}

	if len(ws.created) != 0 {
		t.Errorf("created %d rows, want none", len(ws.created))
	}
}

func TestPublicFormSaysWhetherTheUserMaySubmit(t *testing.T) {
	a, _, _ := submitApp(formTextField("name", false))

	form, appErr := a.GetPublicForm(context.Background(), "token-1", submitter)
	if appErr != nil || !form.CanSubmit {
		t.Errorf("with the right to create rows: %+v, %v; want can_submit", form, appErr)
	}

	a.WorkspaceRoles = noCreateRoles{}

	form, appErr = a.GetPublicForm(context.Background(), "token-1", submitter)
	if appErr != nil || form.CanSubmit {
		t.Errorf("without the right to create rows: %+v, %v; want the form, not to submit", form, appErr)
	}
}

func TestSubmitFormNeedsTheRightToCreateRows(t *testing.T) {
	a, ws, _ := submitApp(formTextField("name", false))
	a.WorkspaceRoles = noCreateRoles{}

	_, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"})
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}
	if len(ws.created) != 0 {
		t.Errorf("created %d rows, want none", len(ws.created))
	}
}

func TestPublicFormListsOnlyTheLinkTablesTheUserSees(t *testing.T) {
	a, _, _ := submitApp(model.WorkspaceFormField{HeaderName: "source", FieldType: "master link", Visible: true})
	a.WorkspaceRoles = formRoles{hiddenTable: "table-4"}

	form, appErr := a.GetPublicForm(context.Background(), "token-1", submitter)
	if appErr != nil {
		t.Fatalf("GetPublicForm: %v", appErr)
	}

	if want := []model.FormLinkTable{{ID: tbl2, Name: "t2"}}; !slices.Equal(form.LinkTables, want) {
		t.Errorf("link tables %+v, want %+v", form.LinkTables, want)
	}
}

func TestSubmitFormChecksValuesAgainstTheirColumns(t *testing.T) {
	field := func(name, fieldType string) model.WorkspaceFormField {
		return model.WorkspaceFormField{HeaderName: name, FieldType: fieldType, Visible: true}
	}

	cases := []struct {
		name      string
		field     model.WorkspaceFormField
		value     any
		wantValue any
	}{
		{"a web link", field("site", "url"), "https://example.com", "https://example.com"},
		{"a script link", field("site", "url"), "javascript:alert(1)", nil},
		{"a link that is not text", field("site", "url"), 5.0, nil},
		{"a number as text", field("amount", "decimal"), " 12.5 ", 12.5},
		{"a number", field("amount", "decimal"), 3.0, 3.0},
		{"a whole number as text", field("amount", "number"), " 12 ", 12.0},
		{"a whole number", field("amount", "number"), 3.0, 3.0},
		{"a decimal as text in a whole number field", field("amount", "number"), "12.5", nil},
		{"a decimal in a whole number field", field("amount", "number"), 0.5, nil},
		{"text in a number field", field("amount", "number"), "twelve", nil},
		{"not a number", field("amount", "decimal"), "NaN", nil},
		{"true in a number field", field("amount", "number"), true, nil},
		{"a linkable table", field("source", "master link"), tbl2, tbl2},
		{"a table the user does not see", field("source", "master link"), "table-4", nil},
		{"a table that is not linkable", field("source", "master link"), tbl1, nil},
		{"a day in a date field", field("deadline", "date"), "2026-03-04", "2026-03-04"},
		{"not a day in a date field", field("deadline", "date"), "next week", nil},
		{"a name of 255 letters", field("name", "text"), strings.Repeat("ā", 255), strings.Repeat("ā", 255)},
		{"a name too long", field("name", "text"), strings.Repeat("a", 256), nil},
		{"a description too long", field("description", "text"), strings.Repeat("a", maxTaskDescription+1), nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws, _ := submitApp(c.field)
			a.WorkspaceRoles = formRoles{hiddenTable: "table-4"}

			_, appErr := submit(a, submitter, model.FormValue{Name: c.field.HeaderName, Value: c.value})
			if c.wantValue == nil {
				if appErr == nil || appErr.Status != http.StatusBadRequest {
					t.Fatalf("want 400, got %v", appErr)
				}
				if len(ws.created) != 0 {
					t.Errorf("created %d rows, want none", len(ws.created))
				}
				return
			}

			if appErr != nil {
				t.Fatalf("SubmitForm: %v", appErr)
			}
			if got := ws.created[0].Values[c.field.HeaderName]; got != c.wantValue {
				t.Errorf("stored %v, want %v", got, c.wantValue)
			}
		})
	}
}

func TestSubmitFormSaysWhatANumberFieldTakes(t *testing.T) {
	cases := []struct {
		fieldType string
		value     any
		wantID    string
	}{
		{"number", "12.5", "workspace.form_submit_whole_number"},
		{"number", "1,5", "workspace.form_submit_whole_number"},
		{"number", "-1,5", "workspace.form_submit_whole_number"},
		{"number", "1,5,6", "workspace.form_submit_number_invalid"},
		{"number", "twelve", "workspace.form_submit_number_invalid"},
		{"decimal", "twelve", "workspace.form_submit_number_invalid"},
		{"number", "10000000000", "workspace.form_submit_number_too_large"},
		{"number", "-10000000000", "workspace.form_submit_number_too_large"},
		{"number", "1e30", "workspace.form_submit_number_too_large"},
		{"decimal", "1000000000000000000", "workspace.form_submit_number_too_large"},
		{"decimal", "-1e30", "workspace.form_submit_number_too_large"},
	}

	for _, c := range cases {
		t.Run(c.fieldType+" "+c.value.(string), func(t *testing.T) {
			a, _, _ := submitApp(model.WorkspaceFormField{HeaderName: "amount", FieldType: c.fieldType, Visible: true})

			_, appErr := submit(a, submitter, model.FormValue{Name: "amount", Value: c.value})
			if appErr == nil || appErr.Status != http.StatusBadRequest || appErr.ID != c.wantID {
				t.Fatalf("want 400 %s, got %v", c.wantID, appErr)
			}
		})
	}
}

func TestSubmitFormTakesTheLargestNumbersItsColumnsHold(t *testing.T) {
	cases := []struct {
		fieldType string
		value     string
		want      float64
	}{
		{"number", "9999999999", 9999999999},
		{"number", "-9999999999", -9999999999},
		{"decimal", "99999999999999990", 99999999999999990},
	}

	for _, c := range cases {
		t.Run(c.fieldType+" "+c.value, func(t *testing.T) {
			a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "amount", FieldType: c.fieldType, Visible: true})

			if _, appErr := submit(a, submitter, model.FormValue{Name: "amount", Value: c.value}); appErr != nil {
				t.Fatalf("SubmitForm: %v", appErr)
			}
			if got := ws.created[0].Values["amount"]; got != c.want {
				t.Errorf("stored %v, want %v", got, c.want)
			}
		})
	}
}

func TestSubmitFormSaysWhenTextIsTooLongForItsColumn(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"name", strings.Repeat("a", 256)},
		{"description", strings.Repeat("ā", maxTaskDescription/2+1)},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: c.name, FieldType: "text", Visible: true})

			_, appErr := submit(a, submitter, model.FormValue{Name: c.name, Value: c.value})
			if appErr == nil || appErr.Status != http.StatusBadRequest || appErr.ID != "workspace.form_submit_text_too_long" {
				t.Fatalf("want 400 workspace.form_submit_text_too_long, got %v", appErr)
			}
			if len(ws.created) != 0 {
				t.Errorf("created %d rows, want none", len(ws.created))
			}
		})
	}
}

func TestSubmitFormRequiredCheckboxMustBeChecked(t *testing.T) {
	for _, checked := range []bool{false, true} {
		a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "agreed", FieldType: "bool", Visible: true, Required: true})

		_, appErr := submit(a, submitter, model.FormValue{Name: "agreed", Value: checked})
		if !checked && (appErr == nil || appErr.Status != http.StatusBadRequest) {
			t.Errorf("unchecked: want 400, got %v", appErr)
		}
		if checked && (appErr != nil || len(ws.created) != 1) {
			t.Errorf("checked: %v, created %d rows; want one", appErr, len(ws.created))
		}
	}
}

func (f *fakeFormSubmitStore) GetMainViewByTableID(workspaceID, tableID string) (string, error) {
	if f.mainViewErr != nil {
		return "", f.mainViewErr
	}

	return "main-" + tableID, nil
}

func TestPublicFormNamesTheGridItOpens(t *testing.T) {
	a, ws, _ := submitApp(formTextField("name", true))
	ws.forms["form-1"].AfterSubmit = model.FormAfterSubmitGrid

	form, appErr := a.GetPublicForm(context.Background(), "token-1", submitter)
	if appErr != nil {
		t.Fatalf("GetPublicForm: %v", appErr)
	}

	if form.GridViewID != "main-"+tbl1 {
		t.Errorf("grid view %q, want the table's main grid", form.GridViewID)
	}
}

type lockingFormStore struct {
	*fakeFormSubmitStore
	locked []string
	tasks  []model.FormTask
}

func (f *lockingFormStore) CreateFormTask(ctx context.Context, workspaceID, tableID string, task model.FormTask, submission model.WorkspaceFormSubmission) (map[string]any, error) {
	f.tasks = append(f.tasks, task)

	return f.fakeFormSubmitStore.CreateFormTask(ctx, workspaceID, tableID, task, submission)
}

func (f *lockingFormStore) LockRowFields(_ context.Context, _, _, taskID string, _ []string) error {
	f.locked = append(f.locked, taskID)
	return nil
}

func statusForm() (*App, *lockingFormStore) {
	a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "status", FieldType: "status", LinkedID: "status-options", SingleSelect: true, Visible: true})
	ws.options = []string{"open", "done"}
	locking := &lockingFormStore{fakeFormSubmitStore: ws}
	a.Store.Workspace = locking
	return a, locking
}

func TestSubmitFormStartsOnlyInAStatusTheRoleMayReach(t *testing.T) {
	a, ws := statusForm()
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{{ToStatus: "open"}}}

	_, appErr := submit(a, submitter, model.FormValue{Name: "status", Value: "done"})
	if appErr == nil || appErr.ID != "workspace.status_move_not_allowed" || len(ws.created) != 0 {
		t.Errorf("got %v with %d rows, want status_move_not_allowed and no row", appErr, len(ws.created))
	}

	if _, appErr := submit(a, submitter, model.FormValue{Name: "status", Value: "open"}); appErr != nil {
		t.Errorf("a status the role may reach: %v, want accepted", appErr)
	}
}

func TestSubmitFormLocksARowArrivingInALockingStatus(t *testing.T) {
	a, ws := statusForm()
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{{ToStatus: "open", LocksRow: true}}}

	taskID, appErr := submit(a, submitter, model.FormValue{Name: "status", Value: "open"})
	if appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}
	if len(ws.tasks) != 1 || ws.tasks[0].ID != taskID || !ws.tasks[0].LocksRow {
		t.Errorf("created %v, want the new row %s to be saved with its lock", ws.tasks, taskID)
	}

	if len(ws.locked) != 0 {
		t.Errorf("locked %v after the save, want the lock taken inside it", ws.locked)
	}
}

func TestSubmitFormRefusesLinksOutsideARecordLimit(t *testing.T) {
	a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true})
	a.WorkspaceRoles = recordLimitAccess{limits: map[string][]string{tbl2: {"row-1"}}}

	_, appErr := submit(a, submitter, model.FormValue{Name: "customers", Value: "row-1, row-2"})
	if appErr == nil || appErr.ID != "workspace.record_not_allowed" || len(ws.created) != 0 {
		t.Errorf("got %v with %d rows, want record_not_allowed and no row", appErr, len(ws.created))
	}

	if _, appErr := submit(a, submitter, model.FormValue{Name: "customers", Value: "row-1"}); appErr != nil {
		t.Errorf("an allowed record: %v, want accepted", appErr)
	}
}

func TestSubmitFormKeepsASingleLinkFieldToOneRecord(t *testing.T) {
	a, ws, _ := submitApp(model.WorkspaceFormField{HeaderName: "customer", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true})
	ws.meta = &model.TableHeaderMeta{
		Links:            map[string]string{"customer": "link-table"},
		LinkedTables:     map[string]model.LinkedTableMeta{"link-table": {ParentTableID: tbl2}},
		SingleLinkFields: map[string]bool{"customer": true},
	}

	_, appErr := submit(a, submitter, model.FormValue{Name: "customer", Value: "row-1, row-2"})
	if appErr == nil || appErr.Status != http.StatusBadRequest || len(ws.created) != 0 {
		t.Errorf("got %v with %d rows, want 400 and no row", appErr, len(ws.created))
	}

	if _, appErr := submit(a, submitter, model.FormValue{Name: "customer", Value: "row-1"}); appErr != nil {
		t.Errorf("one record: %v, want accepted", appErr)
	}
}

// roleLimitedFormApp is submitApp with a name, a note the submitter's role
// hides and a price it lets them only read, which has a default.
func roleLimitedFormApp() (*App, *fakeFormSubmitStore) {
	note := formTextField("note", false)
	note.Label = "Note"
	price := formTextField("price", false)
	price.Label = "Price"
	price.DefaultValue = "12"
	a, ws, _ := submitApp(formTextField("name", false), note, price)
	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"note": model.FieldAccessHidden, "price": model.FieldAccessReadOnly}}}

	return a, ws
}

func TestPublicFormFollowsTheRolesFieldAccess(t *testing.T) {
	a, _ := roleLimitedFormApp()

	form, appErr := a.GetPublicForm(context.Background(), "token-1", submitter)
	if appErr != nil {
		t.Fatalf("GetPublicForm: %v", appErr)
	}

	got := map[string]bool{}
	for _, f := range form.Fields {
		got[f.HeaderName] = f.ReadOnly
	}

	if _, shown := got["note"]; shown || !got["price"] || got["name"] {
		t.Errorf("fields by read-only %v, want no note, price read-only and name to fill in", got)
	}
}

func TestSubmitFormRefusesAFieldTheRoleLimits(t *testing.T) {
	for _, sent := range []model.FormValue{{Name: "note", Value: "LEAKNOTE"}, {Name: "price", Value: "77"}} {
		t.Run(sent.Name, func(t *testing.T) {
			a, ws := roleLimitedFormApp()

			_, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"}, sent)
			if appErr == nil || appErr.ID != "workspace.field_not_editable" || appErr.Status != http.StatusForbidden {
				t.Fatalf("got %v, want 403 workspace.field_not_editable", appErr)
			}

			if len(ws.created) != 0 {
				t.Errorf("created %d rows, want none", len(ws.created))
			}
		})
	}
}

func TestSubmitFormFillsAFieldTheRoleLimitsWithItsDefault(t *testing.T) {
	a, ws := roleLimitedFormApp()

	_, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"}, model.FormValue{Name: "note", Value: ""})
	if appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}

	values := ws.created[0].Values
	if values["price"] != "12" || values["note"] != nil {
		t.Errorf("stored %v, want the price's default and no note", values)
	}
}

func TestFormSubmissionsLeaveOutTheFieldsTheRoleHides(t *testing.T) {
	a, ws := roleLimitedFormApp()
	ws.submissions = []model.WorkspaceFormSubmission{{ID: "s1", FormID: "form-1", TaskID: "task-1"}}
	ws.rows = []map[string]any{{"id": "task-1", "name": "Order", "note": "LEAKNOTE", "price": "77"}}

	page, appErr := a.GetFormSubmissions(context.Background(), wsID, tbl1, "form-1", model.FormSubmissionsFilter{}, 1, *submitter)
	if appErr != nil {
		t.Fatalf("GetFormSubmissions: %v", appErr)
	}

	if slices.ContainsFunc(page.Fields, func(f model.WorkspaceFormField) bool { return f.HeaderName == "note" }) {
		t.Errorf("fields %+v, want no note", page.Fields)
	}

	if row := page.Items[0].Row; row["note"] != nil || row["price"] != "77" {
		t.Errorf("row %v, want the price and no note", row)
	}
}

func TestSubmitFormLeavesTheFieldsTheTableRulesFillToThem(t *testing.T) {
	number := formTextField("number", false)
	number.DefaultValue = "INV-0001"
	a, ws, _ := submitApp(formTextField("name", false), number)
	ws.rules = model.TableRules{AutoNumber: &model.TableAutoNumber{Field: "number"}}

	_, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"}, model.FormValue{Name: "number", Value: "INV-9999"})
	if appErr == nil || appErr.ID != "workspace.field_not_editable" {
		t.Fatalf("got %v, want workspace.field_not_editable", appErr)
	}

	if _, appErr := submit(a, submitter, model.FormValue{Name: "name", Value: "Order"}); appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}

	if v, ok := ws.created[0].Values["number"]; ok {
		t.Errorf("stored number %v, want it left to the auto-number", v)
	}

	form, appErr := a.GetPublicForm(context.Background(), "token-1", submitter)
	if appErr != nil {
		t.Fatalf("GetPublicForm: %v", appErr)
	}

	if i := slices.IndexFunc(form.Fields, func(f model.WorkspaceFormField) bool { return f.HeaderName == "number" }); i < 0 || !form.Fields[i].ReadOnly {
		t.Errorf("fields %+v, want the number read-only", form.Fields)
	}
}

// A link to rows of a table the submitter does not see is not taken from
// them, as an app does not take it: the row links to nothing they named, and
// an id they guessed is neither checked nor stored.
func TestSubmitFormDropsALinkToATableTheSubmitterCannotRead(t *testing.T) {
	a, ws, _ := submitApp(
		formTextField("name", true),
		model.WorkspaceFormField{HeaderName: "customers", FieldType: "link", LinkedID: "link-table", ParentTableID: tbl2, Visible: true, Required: true},
	)
	a.WorkspaceRoles = formRoles{hiddenTable: tbl2}

	_, appErr := submit(a, submitter,
		model.FormValue{Name: "name", Value: "Order"},
		model.FormValue{Name: "customers", Value: "row-1"},
	)
	if appErr != nil {
		t.Fatalf("SubmitForm: %v", appErr)
	}

	if len(ws.created) != 1 || len(ws.created[0].Links["customers"]) != 0 {
		t.Errorf("created %+v, want one row that links to no customer", ws.created)
	}
}
