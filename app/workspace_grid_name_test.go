// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestWithNameColumnKeepsNameShownAndAfterID(t *testing.T) {
	cases := map[string]string{
		"hidden and unordered": `[{"name":"name","visible":false},{"name":"headerOrder","value":["c1","id","name","c2"]}]`,
		"missing everywhere":   `[{"name":"c1","visible":true},{"name":"headerOrder","value":["id","c1"]}]`,
	}

	for label, in := range cases {
		var items []map[string]interface{}
		if err := json.Unmarshal([]byte(withNameColumn(in)), &items); err != nil {
			t.Fatalf("%s: %v", label, err)
		}

		var shown bool
		var order interface{}
		for _, it := range items {
			if it["name"] == "name" {
				shown = it["visible"] == true
			}

			if it["name"] == "headerOrder" {
				order = it["value"]
			}
		}

		if !shown {
			t.Errorf("%s: name not shown in %v", label, items)
		}

		got, _ := order.([]interface{})
		if len(got) < 2 || got[0] != "id" || got[1] != "name" {
			t.Errorf("%s: headerOrder %v does not start id, name", label, got)
		}
	}
}

func TestWithNameColumnLeavesOtherOrdersAlone(t *testing.T) {
	for _, in := range []string{`not json`, `null`, ``} {
		if got := withNameColumn(in); !reflect.DeepEqual(got, in) {
			t.Errorf("withNameColumn(%q) = %q", in, got)
		}
	}
}

func TestTheNameFieldCannotBeDeleted(t *testing.T) {
	a, _ := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeFieldDeleteStore{a.Store.Workspace.(perUserRoleStore)}

	_, appErr := a.DeleteWorkspaceTableField(context.Background(), "ws-a", "t-a", "name", false, "", workspaceAdmin)
	if appErr == nil || appErr.ID != "workspace.name_field_required" {
		t.Fatalf("deleting the name field: %v", appErr)
	}
}
