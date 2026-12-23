// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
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

func TestAViewOrderThatHidesOrDropsNameIsRefused(t *testing.T) {
	for label, order := range map[string]string{
		"hidden":         `[{"name":"name","visible":false},{"name":"c1","visible":true},{"name":"headerOrder","value":["id","name","c1"]}]`,
		"no entry":       `[{"name":"c1","visible":true},{"name":"headerOrder","value":["id","name","c1"]}]`,
		"not in order":   `[{"name":"name","visible":true},{"name":"c1","visible":true},{"name":"headerOrder","value":["id","c1"]}]`,
		"empty columns":  `[]`,
		"no name at all": `[{"name":"headerOrder","value":["id","c1"]}]`,
	} {
		if !dropsNameColumn(order) {
			t.Errorf("%s: %s was not refused", label, order)
		}
	}

	for label, order := range map[string]string{
		"kept, reordered": `[{"name":"name","visible":true},{"name":"headerOrder","value":["c1","name","id"]}]`,
		"visible unsaid":  `[{"name":"name"},{"name":"headerOrder","value":["id","name"]}]`,
		"not a list":      `{"fields":[]}`,
		"not json":        `nope`,
	} {
		if dropsNameColumn(order) {
			t.Errorf("%s: %s was refused", label, order)
		}
	}
}

func TestHidingNameByDisplayNameUpdateIsRefusedAndNothingIsStored(t *testing.T) {
	a, base := taskWriteApp()
	ws := &fakeDisplayNameStore{
		fakeTaskWriteStore: base,
		order:              `[{"name":"name","display_name":"Name","visible":true,"width":"150"}]`,
		fields:             map[string]model.WorkspaceFieldData{"name": {Name: "name"}},
	}
	a.Store.Workspace = ws
	before := ws.order

	_, appErr := a.UpdateDisplayName(context.Background(), "ws", "t-a", "v-1", "Title", "name", false, workspaceAdmin)
	if appErr == nil || appErr.ID != "workspace.name_column_required" || appErr.Status != http.StatusBadRequest {
		t.Fatalf("got %v, want workspace.name_column_required/400", appErr)
	}

	if ws.order != before || ws.renamed != "" {
		t.Errorf("order %s, renamed %q: a refused request wrote something", ws.order, ws.renamed)
	}

	if _, appErr := a.UpdateDisplayName(context.Background(), "ws", "t-a", "v-1", "Title", "name", true, workspaceAdmin); appErr != nil {
		t.Errorf("renaming Name while it stays shown: %v", appErr)
	}
}

type fakeHeadersStore struct {
	*fakeDisplayNameStore
}

func (f fakeHeadersStore) GetViewItemOrder(_, _, _ string) ([]byte, error) {
	return []byte(f.order), nil
}

func TestHeaderOrderWithoutNameIsRefused(t *testing.T) {
	a, base := taskWriteApp()
	ws := &fakeDisplayNameStore{fakeTaskWriteStore: base, order: `[{"name":"name","visible":true},{"name":"c1","visible":true},{"name":"headerOrder","value":["id","name","c1"]}]`}
	a.Store.Workspace = fakeHeadersStore{ws}
	before := ws.order

	_, appErr := a.UpdateGridHeaders(context.Background(), "ws", "t-a", []model.WorkspaceHeaders{{Name: "id"}, {Name: "c1"}}, workspaceAdmin, "v-1")
	if appErr == nil || appErr.ID != "workspace.name_column_required" || appErr.Status != http.StatusBadRequest {
		t.Fatalf("got %v, want workspace.name_column_required/400", appErr)
	}

	if ws.order != before {
		t.Errorf("order %s: a refused request wrote something", ws.order)
	}
}

func TestOmittedColumnsAreKeptHiddenWhenAViewIsUpdated(t *testing.T) {
	stored := `[{"name":"name","visible":true},{"name":"c1","visible":true},{"name":"headerOrder","value":["id","name","c1"]}]`
	sent := `[{"name":"name","visible":true},{"name":"headerOrder","value":["id","name"]}]`

	var got []map[string]interface{}
	if err := json.Unmarshal([]byte(withOmittedColumns(stored, sent)), &got); err != nil {
		t.Fatal(err)
	}

	var c1 map[string]interface{}
	var header []interface{}
	for _, it := range got {
		switch it["name"] {
		case "c1":
			c1 = it
		case "headerOrder":
			header, _ = it["value"].([]interface{})
		}
	}

	if c1 == nil || c1["visible"] != false {
		t.Fatalf("c1 was not kept hidden: %v", got)
	}

	if !slices.Contains(header, interface{}("c1")) {
		t.Fatalf("c1 missing from headerOrder: %v", header)
	}

	if withOmittedColumns(stored, stored) != stored {
		t.Fatal("a full order was changed")
	}
}
