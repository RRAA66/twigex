// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// labelRules works an item's label out from its name and due date.
type labelRules struct{ sumRules }

func (r labelRules) Calculate(_ context.Context, tableID string, rows []map[string]any) []map[string]string {
	out := make([]map[string]string, len(rows))
	for i, row := range rows {
		out[i] = map[string]string{}
		if tableID != "t-items" {
			continue
		}

		due := row["due_date"]
		if d, ok := due.(time.Time); ok {
			due = d.Format(time.DateOnly)
		}

		out[i]["label"] = fmt.Sprintf("%v|%v", row["name"], due)
	}

	return out
}

func TestARowsCalculationsReadTheDateAndNameItsSaveWorksOut(t *testing.T) {
	w, _ := setupDocuments(t, false)
	mustExec(t, "ALTER TABLE zz_items ADD COLUMN label TEXT NULL")
	w.SetDocumentRules(labelRules{})
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", Rules: model.TableRules{
		AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "IT-", Padding: 4},
		NameFrom:   &model.TableNameFrom{Field: "number"},
		SetFields:  []model.TableSetField{{Field: "due_date", Formula: model.FormulaSpec{Type: "expression", Source: "amount"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.CreateTask(context.Background(), "ws", "t-items", "", "u1", "", "l9", 1, map[string]any{"amount": "5"}); err != nil {
		t.Fatal(err)
	}

	if got := cell(t, "zz_items", "l9", "label"); got != "IT-0001|2026-01-06" {
		t.Errorf("label %q, want the number the row is named after and the due date its amount gives", got)
	}
}

func TestUnmarkingLinesDropsTheParentsTotalsOverThem(t *testing.T) {
	w, _ := setupDocuments(t, true)
	ctx := context.Background()
	other := model.TableTotalRule{TargetField: "net", LinesTableID: "t-other", SourceField: "amount", Op: "SUM"}
	err := w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "t-inv", WorkspaceID: "ws", Rules: model.TableRules{
		Totals:     []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-items", SourceField: "amount", Op: "SUM"}, other},
		AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "INV-", Padding: 4},
	}})
	if err != nil {
		t.Fatal(err)
	}

	err = w.UnmarkLines(ctx, model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice"})
	if err != nil {
		t.Fatal(err)
	}

	all, err := w.GetTableRules(ctx, []string{"t-inv", "t-items"})
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range all {
		switch r.TableID {
		case "t-items":
			if r.LinesOfTableID != "" || r.LinesLinkField != "" {
				t.Errorf("items still marked: %+v", r)
			}
		case "t-inv":
			if len(r.Rules.Totals) != 1 || r.Rules.Totals[0] != other || r.Rules.AutoNumber == nil {
				t.Errorf("invoice rules %+v, want only the total over another table, and the numbering", r.Rules)
			}
		}
	}
}

func TestATableTheRulesUseIsNotDeleted(t *testing.T) {
	w, _ := setupDocuments(t, true)
	ctx := context.Background()
	cleanTables(t, "workspace_fields")
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, updated_at, deleted_at)
		VALUES ('f-invoice', 'ws', 't-items', 'invoice', 'Invoice', 'link', 1, 0, 0), ('f-number', 'ws', 't-items', 'number', 'Item number', 'text', 1, 0, 0)`)
	mustExec(t, "UPDATE workspace_tables SET display_name = 'Items' WHERE id = 't-items'")

	refused := func(tableID string, want model.TableUsedByRulesError) {
		t.Helper()
		_, err := w.DeleteTable(context.Background(), "ws", tableID, 5)
		var used *model.TableUsedByRulesError
		if !errors.As(err, &used) || *used != want {
			t.Errorf("delete %s: %v, want it refused naming %+v", tableID, err, want)
		}
	}

	refused("t-inv", model.TableUsedByRulesError{Table: "Items", Field: "Invoice"})
	refused("t-items", model.TableUsedByRulesError{Table: "Items", Field: "Invoice"})

	err := w.UnmarkLines(ctx, model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice",
		Rules: model.TableRules{FetchFrom: []model.TableFetchRule{{Field: "number", LinkField: "invoice", Col: "name"}}}})
	if err != nil {
		t.Fatal(err)
	}

	refused("t-inv", model.TableUsedByRulesError{Table: "Items", Field: "Item number"})

	if err := w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", Rules: model.TableRules{NameFrom: &model.TableNameFrom{Field: "invoice"}}}); err != nil {
		t.Fatal(err)
	}

	refused("t-inv", model.TableUsedByRulesError{Table: "Items", Field: "Name"})

	if err := w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws"}); err != nil {
		t.Fatal(err)
	}

	if _, err := w.DeleteTable(context.Background(), "ws", "t-inv", 5); err != nil {
		t.Errorf("delete of a table no rule uses: %v", err)
	}
}

func TestARowIsNamedAfterItsDropdownsOption(t *testing.T) {
	w, _ := setupDocuments(t, false)
	createDynamicTable(t, "zz_items_kind", func(w *workspaceRepository, name string) error {
		_, err := w.Db.Exec("CREATE TABLE `" + name + "` (id VARCHAR(36) PRIMARY KEY, name VARCHAR(255), color VARCHAR(255))")
		return err
	})
	mustExec(t, "INSERT INTO zz_items_kind (id, name) VALUES ('o1', 'Gold')")
	mustExec(t, "ALTER TABLE zz_items ADD COLUMN kind VARCHAR(36) NULL")
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('o-kind', 'ws', 'zz_items_kind', '', 0, 1, 't-items', 0, '', '', 0)`)
	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, deleted_at) VALUES ('r-kind', 'ws', 't-items', 'o-kind', 'kind', 1, 0)`)
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", Rules: model.TableRules{NameFrom: &model.TableNameFrom{Field: "kind"}}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.CreateTask(context.Background(), "ws", "t-items", "", "u1", "", "l9", 1, map[string]any{"kind": "o1"}); err != nil {
		t.Fatal(err)
	}

	if got := cell(t, "zz_items", "l9", "name"); got != "Gold" {
		t.Errorf("name %q, want the option's name", got)
	}
}
