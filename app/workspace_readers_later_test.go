// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store/sqlstore"
)

const manyReaders = 20500

// A customer whose rate 20k+ invoices look up saves at once: the invoices
// are worked out again after the save, in batches, each batch telling the
// invoices' viewers to read them again, and then all show the new rate.
func TestARowReadByManyLookupsSavesWithoutWorkingThemAllOut(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	s.a.Store.Jobs = sqlstore.NewJobsRepository(s.db)
	ctx := context.Background()

	customers := s.table("Customers")
	rate := s.field(customers, "decimal", "", "Rate", nil)
	invoices := s.table("Invoices")
	customer := s.field(invoices, "link", customers, "Customer", nil)
	qty := s.field(invoices, "number", "", "Qty", nil)
	looked := s.field(invoices, "calculations", "", "Rate", &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: customers}, {Type: "link", Value: customer}, {Type: "source", Value: rate}, {Type: "op", Value: "LOOKUP"},
	}})
	due := s.field(invoices, "calculations", "", "Due", &model.FormulaSpec{Type: "expression", Source: "[" + qty + "] * [" + looked + "]"})

	c := s.task(customers, "Acme")
	s.set(s.boss, customers, c, rate, "2")

	first := s.task(invoices, "Invoice 0")
	s.set(s.boss, invoices, first, qty, "1")
	if _, appErr := s.a.ChangeTaskLinks(ctx, s.ws, invoices, first, customer, []string{c}, nil, s.boss, false); appErr != nil {
		t.Fatalf("link: %v", appErr)
	}

	name, err := s.a.Store.Workspace.GetTableName(invoices)
	if err != nil {
		t.Fatalf("invoices table: %v", err)
	}

	var junction, linkTableID string
	if err := s.db.QueryRow(`SELECT t.name, t.id FROM workspace_relationships r JOIN workspace_tables t ON t.id = r.linked_table_id
		WHERE r.table_id = ? AND r.table_name = ? AND r.deleted_at = 0`, invoices, customer).Scan(&junction, &linkTableID); err != nil {
		t.Fatalf("junction: %v", err)
	}

	sumQty := 1
	for start := 1; start < manyReaders; start += 1000 {
		var rows, links []string
		var rowArgs, linkArgs []any
		for i := start; i < min(start+1000, manyReaders); i++ {
			id := model.NewID()
			q := i%7 + 1
			sumQty += q
			rows = append(rows, "(?, ?, ?, ?, ?)")
			rowArgs = append(rowArgs, id, fmt.Sprintf("Invoice %d", i), time.Now().UnixMilli(), s.boss.ID, q)
			links = append(links, "(UUID(), ?, ?, ?, ?)")
			linkArgs = append(linkArgs, invoices, id, linkTableID, c)
		}

		if _, err := s.db.Exec("INSERT INTO `"+name+"` (id, name, created_at, created_by, `"+qty+"`) VALUES "+strings.Join(rows, ", "), rowArgs...); err != nil {
			t.Fatalf("seed invoices: %v", err)
		}

		if _, err := s.db.Exec("INSERT INTO `"+junction+"` (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES "+strings.Join(links, ", "), linkArgs...); err != nil {
			t.Fatalf("seed links: %v", err)
		}
	}

	for after := ""; ; {
		if after, err = s.a.Store.Workspace.RefreshStoredValues(ctx, invoices, s.a.rowFormulasOf(ctx, invoices), after, refreshBatch); err != nil {
			t.Fatalf("store the seeded invoices: %v", err)
		}

		if after == "" {
			break
		}
	}

	wrong := func(r int) int {
		var n int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM `"+name+"` WHERE (deleted_at IS NULL OR deleted_at = 0) AND CAST(`"+due+"` AS DECIMAL(20,2)) <> `"+qty+"` * ?", r).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}

		return n
	}

	if n := wrong(2); n != 0 {
		t.Fatalf("%d seeded invoices are not due qty x 2", n)
	}

	s.heard(s.boss)

	started := time.Now()
	s.set(s.boss, customers, c, rate, "3")
	saved := time.Since(started)
	t.Logf("the save of a rate %d invoices read took %v", manyReaders, saved)

	if saved > time.Second {
		t.Errorf("the save took %v, want under 1s", saved)
	}

	started = time.Now()
	jobs := s.runStoreReadersJobs()
	t.Logf("%d jobs stored the readers again in %v", jobs, time.Since(started))

	if n := wrong(3); n != 0 {
		t.Errorf("%d invoices are not due qty x 3 once the jobs are done", n)
	}

	refreshed := 0
	for _, change := range s.heard(s.boss) {
		if change["type"] == "stored_values_refreshed" && change["table_id"] == invoices {
			refreshed++
		}
	}

	if batches := manyReaders/1000 + 1; refreshed == 0 || refreshed > batches+1 {
		t.Errorf("the invoices' viewers were told to read them again %d times, want once a batch, at most %d", refreshed, batches+1)
	}

	footer, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, invoices, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatalf("footer: %v", appErr)
	}

	if got, want := fmt.Sprint(footer[due]), fmt.Sprint(sumQty*3); got != want && got != want+".00" {
		t.Errorf("the footer of Due is %s, want %s", got, want)
	}
}

// runStoreReadersJobs runs the readers' jobs queued so far, and those they
// queue, as the job registry would.
func (s *realtimeScene) runStoreReadersJobs() int {
	s.t.Helper()

	ran := 0
	for {
		job, err := s.a.Store.Jobs.ClaimNextPending()
		if err != nil {
			s.t.Fatalf("claim: %v", err)
		}

		if job == nil {
			return ran
		}

		if job.Type != model.JobTypeStoreReaders {
			continue
		}

		if err := (storeReadersJob{s.a}).Run(context.Background(), job); err != nil {
			s.t.Fatalf("job %s: %v", job.ID, err)
		}

		ran++
	}
}
