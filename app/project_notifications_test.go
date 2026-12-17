// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

type fakeNotifyWorkspaceStore struct {
	store.WorkspaceStore
	members []model.WorkspaceMember
}

func (f fakeNotifyWorkspaceStore) GetMembers(string) ([]model.WorkspaceMember, error) {
	return f.members, nil
}

type fakeNotifyUserStore struct {
	store.UserStore
}

func (f fakeNotifyUserStore) GetByIDs(ids []string) ([]model.User, error) {
	users := []model.User{}

	for _, id := range ids {
		users = append(users, model.User{ID: id, Role: model.SystemAdminRoleId})
	}

	return users, nil
}

func (f fakeNotifyUserStore) Get(string) (*model.User, error) {
	return nil, errors.New("not needed in this test")
}

type fakeNotifyStore struct {
	store.NotificationStore
	mu    sync.Mutex
	saved []string
}

func (f *fakeNotifyStore) Create(_ model.User, receiver string, _ string, _ string, _ string, props map[string]interface{}) (*model.NotificationMessage, error) {
	encoded, err := json.Marshal(props)
	if err != nil {
		return nil, err
	}

	f.mu.Lock()
	f.saved = append(f.saved, string(encoded))
	f.mu.Unlock()

	message := &model.NotificationMessage{ID: "n-" + receiver, Receiver: receiver, Details: props}

	return message, nil
}

type fakeNotifyPreferenceStore struct {
	store.PreferencesStore
}

func (f fakeNotifyPreferenceStore) GetNotifications(string, string) ([]model.Preference, error) {
	return nil, nil
}

func TestProjectNotificationsDoNotShareOneMessage(t *testing.T) {
	members := []model.WorkspaceMember{}

	for index := range 20 {
		members = append(members, model.WorkspaceMember{UserID: fmt.Sprintf("member-%d", index)})
	}

	notifications := &fakeNotifyStore{}

	a := &App{
		Server: Server{NotificationHub: newHub()},
		Store: store.Store{
			Workspace:     fakeNotifyWorkspaceStore{members: members},
			User:          fakeNotifyUserStore{},
			Notifications: notifications,
			Preferences:   fakeNotifyPreferenceStore{},
		},
	}

	creator := model.User{ID: "creator"}
	props := map[string]any{"taskName": "Write the report"}

	a.createProjectNotification("workspace-1", creator, model.NOTIFICATION_PROJECT_TASK_CREATED, props)

	time.Sleep(200 * time.Millisecond)

	notifications.mu.Lock()
	defer notifications.mu.Unlock()

	if len(notifications.saved) != len(members) {
		t.Fatalf("want %d notifications, got %d", len(members), len(notifications.saved))
	}

	for _, saved := range notifications.saved {
		if strings.Contains(saved, `"message"`) {
			t.Fatalf("want each notification saved without another member's message, got %s", saved)
		}
	}
}

// fakeRowNotifyStore lists the members for a notification and answers which
// rows limited users see from a fixed set.
type fakeRowNotifyStore struct {
	fakeScopedTaskStore
	members []model.WorkspaceMember
}

func (f fakeRowNotifyStore) GetMembers(string) ([]model.WorkspaceMember, error) {
	return f.members, nil
}

type fakeOneNotifyUserStore struct {
	fakeNotifyUserStore
}

func (fakeOneNotifyUserStore) Get(id string) (*model.User, error) {
	return &model.User{ID: id, Role: model.SystemAdminRoleId}, nil
}

func rowNotifyApp(roles changeRoles, visible map[string]bool, exists bool) (*App, *fakeNotifyStore) {
	ids := []string{"member", "hidden", "assigned"}
	a, _ := scopedChangeApp(ids, roles, visible)
	scoped := a.Store.Workspace.(fakeScopedTaskStore)
	if !exists {
		delete(scoped.rows, "row-1")
	}
	members := []model.WorkspaceMember{}
	for _, id := range ids {
		members = append(members, model.WorkspaceMember{UserID: id})
	}
	notifications := &fakeNotifyStore{}
	a.Store.Workspace = fakeRowNotifyStore{fakeScopedTaskStore: scoped, members: members}
	a.Store.Notifications = notifications
	a.Store.Preferences = fakeNotifyPreferenceStore{}
	a.Store.User = fakeOneNotifyUserStore{}

	return a, notifications
}

func notifiedUsers(t *testing.T, saved *fakeNotifyStore, notify func()) []string {
	t.Helper()
	notify()
	time.Sleep(100 * time.Millisecond)
	saved.mu.Lock()
	defer saved.mu.Unlock()
	return slices.Clone(saved.saved)
}

func TestRowNotificationsGoOnlyToUsersWhoSeeTheRow(t *testing.T) {
	roles := changeRoles{hidden: map[string]bool{"hidden": true}, assignedOnly: map[string]bool{"assigned": true}}
	props := map[string]any{"taskName": "Secret row", "tableID": "t-tasks", "taskID": "row-1"}
	creator := model.User{ID: "creator"}

	for _, tc := range []struct {
		name    string
		visible bool
		exists  bool
		want    int
	}{
		{"row outside the limited user's rows", false, true, 1},
		{"row the limited user sees", true, true, 2},
		{"row that is gone, judged by its table", false, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, saved := rowNotifyApp(roles, map[string]bool{"row-1": tc.visible}, tc.exists)
			got := notifiedUsers(t, saved, func() {
				a.createProjectNotification("ws-a", creator, model.NOTIFICATION_PROJECT_TASK_CREATED, props)
			})
			if len(got) != tc.want {
				t.Fatalf("got %d notifications, want %d (member always, hidden never)", len(got), tc.want)
			}
		})
	}
}

func TestANotificationToOneUserNeedsTheRowToo(t *testing.T) {
	roles := changeRoles{hidden: map[string]bool{"hidden": true}}
	a, saved := rowNotifyApp(roles, nil, true)
	props := map[string]any{"userID": "hidden", "taskName": "Secret row", "tableID": "t-tasks", "taskID": "row-1"}

	got := notifiedUsers(t, saved, func() {
		a.createProjectNotification("ws-a", model.User{ID: "creator"}, model.NOTIFICATION_TASK_COMMENT, props)
	})
	if len(got) != 0 {
		t.Fatalf("a user who cannot see the table was notified: %v", got)
	}
}

func TestAStatusNotificationSkipsWhoseRoleHidesStatus(t *testing.T) {
	roles := changeRoles{restricted: map[string]map[string]string{"hidden": {"status": model.FieldAccessHidden}}}
	a, saved := rowNotifyApp(roles, nil, true)
	props := map[string]any{"userID": "hidden", "statusName": "Done", "changedField": "status", "tableID": "t-tasks", "taskID": "row-1"}

	got := notifiedUsers(t, saved, func() {
		a.createProjectNotification("ws-a", model.User{ID: "creator"}, model.NOTIFICATION_PROJECT_TASK_STATUS_CHANGED, props)
	})
	if len(got) != 0 {
		t.Fatalf("a user whose role hides status was told the new status: %v", got)
	}

	props["userID"] = "member"
	got = notifiedUsers(t, saved, func() {
		a.createProjectNotification("ws-a", model.User{ID: "creator"}, model.NOTIFICATION_PROJECT_TASK_STATUS_CHANGED, props)
	})
	if len(got) != 1 {
		t.Fatalf("got %d notifications for a user who sees status, want 1", len(got))
	}
}
