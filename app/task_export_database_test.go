// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

// Without a sort chosen, the export lists each table's rows in the order its
// grid shows them: a table of lines by their parents, any other newest first.
func TestTaskExportListsEachTableInItsGridsOrder(t *testing.T) {
	s := newRealtimeScene(t, 3, 2, false)
	ctx := context.Background()

	export, appErr := s.a.PrepareTaskExport(ctx, []string{s.ws}, s.boss, model.FilterPayload{}, "UTC", "24h", nil)
	if appErr != nil {
		t.Fatalf("prepare export: %v", appErr)
	}

	var out bytes.Buffer
	if err := export.WriteCSV(ctx, &out, nil); err != nil {
		t.Fatalf("export: %v", err)
	}

	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(out.Bytes(), []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatalf("read the export: %v", err)
	}

	for _, tableID := range []string{s.orders, s.lines} {
		table, appErr := s.a.GetFilteredTableData(ctx, s.ws, tableID, "", model.FilterPayload{Limit: 500}, s.boss, false)
		if appErr != nil {
			t.Fatalf("grid of %s: %v", tableID, appErr)
		}

		var grid []string
		for _, row := range table.DataBase {
			grid = append(grid, fmt.Sprint(row["name"]))
		}

		var exported []string
		for _, record := range records[1:] {
			if slices.Contains(grid, record[0]) {
				exported = append(exported, record[0])
			}
		}

		if !slices.Equal(exported, grid) {
			t.Errorf("the export lists %s as %v, its grid as %v", tableID, exported, grid)
		}
	}
}
