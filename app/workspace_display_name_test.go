// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

type fakeDisplayNameStore struct {
	*fakeTaskWriteStore
	order   string
	fields  map[string]model.WorkspaceFieldData
	renamed string
}

func (f *fakeDisplayNameStore) GetGridViewItemOrder(_, _, _ string) ([]byte, error) {
	return []byte(f.order), nil
}

func (f *fakeDisplayNameStore) UpdateViewItemOrder(_, _, _ string, order []byte) error {
	f.order = string(order)
	return nil
}

func (f *fakeDisplayNameStore) UpdateFieldDisplayName(_, _, _, name string) error {
	f.renamed = name
	return nil
}

func (f *fakeDisplayNameStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{Fields: f.fields}, nil
}

func TestAColumnMissingFromTheViewsOrderIsRenamedAndPutInIt(t *testing.T) {
	a, base := taskWriteApp()
	ws := &fakeDisplayNameStore{
		fakeTaskWriteStore: base,
		order:              `[{"name":"name","display_name":"Name","visible":true,"width":"150"}]`,
		fields:             map[string]model.WorkspaceFieldData{"cnew": {Name: "cnew"}},
	}
	a.Store.Workspace = ws

	_, appErr := a.UpdateDisplayName(context.Background(), "ws", "t-a", "v-1", "Renamed", "cnew", true, workspaceAdmin)
	if appErr != nil {
		t.Fatalf("a column of the table the view's order lacks: %v", appErr)
	}

	var order []model.TaskOrderField
	if err := json.Unmarshal([]byte(ws.order), &order); err != nil {
		t.Fatal(err)
	}

	if len(order) != 2 || order[1].Name != "cnew" || order[1].DisplayName != "Renamed" || !order[1].Visible || ws.renamed != "Renamed" {
		t.Errorf("order %s, renamed %q: want the column added under its new name", ws.order, ws.renamed)
	}

	_, appErr = a.UpdateDisplayName(context.Background(), "ws", "t-a", "v-1", "x", "nothing", true, workspaceAdmin)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("a column the table does not have: got %v, want 404", appErr)
	}
}
