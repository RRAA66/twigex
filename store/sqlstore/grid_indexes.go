// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// GetGridTables names the task tables and the link tables of every
// workspace, which a grid reads.
func (w *workspaceRepository) GetGridTables(ctx context.Context) (tasks, links []string, err error) {
	rows, err := w.Db.QueryContext(ctx, `SELECT name, linked FROM workspace_tables
		WHERE single_select = 0 AND (deleted_at IS NULL OR deleted_at = 0) ORDER BY name`)
	if err != nil {
		return nil, nil, err
	}

	defer rows.Close()

	for rows.Next() {
		var name string
		var linked bool
		if err := rows.Scan(&name, &linked); err != nil {
			return nil, nil, err
		}

		if linked {
			links = append(links, name)
		} else {
			tasks = append(tasks, name)
		}
	}

	return tasks, links, rows.Err()
}

// EnsureGridIndexes gives a task table, or a link table with link set, the
// indexes a table of its kind is made with today that it lacks, built
// without stopping its writes. An index that starts with the same columns is
// as good as one of the layout's.
func (w *workspaceRepository) EnsureGridIndexes(ctx context.Context, tableName string, link bool) error {
	table, err := quoteIdent(tableName)
	if err != nil {
		return err
	}

	layout := taskTableLayout
	if link {
		layout = linkTableLayout
	}

	have, err := w.indexColumns(ctx, tableName)
	if err != nil {
		return err
	}

	columns, err := w.columnSet(ctx, tableName)
	if err != nil || len(columns) == 0 {
		return err
	}

	conn, err := w.Db.Conn(ctx)
	if err != nil {
		return err
	}

	defer conn.Close()

	if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET SESSION lock_wait_timeout = %d", typedDDLWait)); err != nil {
		return err
	}

	for _, want := range layout.indexes {
		if slices.ContainsFunc(have, func(got []string) bool { return len(got) >= len(want) && slices.Equal(got[:len(want)], want) }) {
			continue
		}

		if slices.ContainsFunc(want, func(c string) bool { return !columns[c] }) {
			continue
		}

		name, err := quoteIdent(shortIndexName(tableName, strings.Join(want, "_")))
		if err != nil {
			return err
		}

		add := fmt.Sprintf("ALTER TABLE %s ADD INDEX %s (%s), ALGORITHM=INPLACE, LOCK=NONE", table, name, strings.Join(want, ", "))
		if err := ignoreDuplicate(execEither(ctx, conn, add)); err != nil {
			return fmt.Errorf("index (%s) of %s: %w", strings.Join(want, ", "), tableName, err)
		}
	}

	return nil
}

// indexColumns lists the columns of each index of a table, in order.
func (w *workspaceRepository) indexColumns(ctx context.Context, tableName string) ([][]string, error) {
	rows, err := w.Db.QueryContext(ctx, `SELECT INDEX_NAME, COLUMN_NAME FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? ORDER BY INDEX_NAME, SEQ_IN_INDEX`, tableName)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	byName := map[string][]string{}
	var names []string
	for rows.Next() {
		var index, column string
		if err := rows.Scan(&index, &column); err != nil {
			return nil, err
		}

		if byName[index] == nil {
			names = append(names, index)
		}

		byName[index] = append(byName[index], column)
	}

	indexes := make([][]string, 0, len(names))
	for _, name := range names {
		indexes = append(indexes, byName[name])
	}

	return indexes, rows.Err()
}
