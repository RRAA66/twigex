// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/twigex/twigex/model"
)

// tasksByDueDatePart is how many rows StreamTasksByDueDate reads at a time.
const tasksByDueDatePart = 5000

// StreamTasksByDueDate is StreamTableRows in the task report's order: by due
// date, tasks without one last, then by when they were made and their id. It
// reads a part of the rows at a time along the indexes on due_date and
// created_at, all in one snapshot, so the database never sorts the whole
// table before the first row is sent.
func (w *workspaceRepository) StreamTasksByDueDate(ctx context.Context, tableName string, filter model.SQLFilter, fn func(map[string]interface{}) error) error {
	return w.streamTasksByDueDate(ctx, tableName, filter, tasksByDueDatePart, fn)
}

func (w *workspaceRepository) streamTasksByDueDate(ctx context.Context, tableName string, filter model.SQLFilter, part int, fn func(map[string]interface{}) error) error {
	if err := checkIdents(tableName); err != nil {
		return err
	}

	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback() }()

	table := "`" + tableName + "` AS main"
	where := taskSourceWhere
	if filter.SQL != "" {
		where += " AND " + filter.SQL
	}

	// The bounds of each part are written into the query rather than passed
	// as arguments, so its rows come back with the same value types as one
	// query over them all would give.
	read := func(condition, order string, seen func(map[string]interface{})) error {
		rows, err := tx.QueryContext(ctx, "SELECT main.* FROM "+table+" WHERE "+where+" AND "+condition+" ORDER BY "+order, filter.Args...)
		if err != nil {
			return err
		}

		defer rows.Close()

		return handOverRows(rows, func(row map[string]interface{}) error {
			seen(row)

			return fn(row)
		})
	}

	none := func(map[string]interface{}) {}

	after := ""
	for {
		var upTo any
		err := tx.QueryRowContext(ctx, "SELECT main.due_date FROM "+table+" WHERE main.due_date IS NOT NULL"+after+
			" ORDER BY main.due_date LIMIT 1 OFFSET "+strconv.Itoa(part-1)).Scan(&upTo)
		if errors.Is(err, sql.ErrNoRows) {
			if err := read("main.due_date IS NOT NULL"+after, "main.due_date, main.created_at, main.id", none); err != nil {
				return err
			}

			break
		}

		if err != nil {
			return err
		}

		bound, err := sqlLiteral(upTo)
		if err != nil {
			return err
		}

		if err := read("main.due_date IS NOT NULL"+after+" AND main.due_date <= "+bound, "main.due_date, main.created_at, main.id", none); err != nil {
			return err
		}

		after = " AND main.due_date > " + bound
	}

	if err := read("main.due_date IS NULL AND main.created_at IS NULL", "main.id", none); err != nil {
		return err
	}

	after = " AND main.created_at IS NOT NULL"
	for {
		count := 0
		var made, id any
		err := read("main.due_date IS NULL"+after, "main.created_at, main.id LIMIT "+strconv.Itoa(part), func(row map[string]interface{}) {
			count++
			made, id = row["created_at"], row["id"]
		})
		if err != nil || count < part {
			return err
		}

		madeAt, err := sqlLiteral(made)
		if err != nil {
			return err
		}

		lastID, err := sqlLiteral(id)
		if err != nil {
			return err
		}

		after = " AND (main.created_at > " + madeAt + " OR main.created_at = " + madeAt + " AND main.id > " + lastID + ")"
	}
}

var (
	literalNumber = regexp.MustCompile(`^-?[0-9]+$`)
	literalText   = regexp.MustCompile(`^[A-Za-z0-9 :._-]*$`)
)

// sqlLiteral writes a value read from a row as SQL. Only numbers and text
// that cannot end a quoted string are written.
func sqlLiteral(v any) (string, error) {
	switch value := v.(type) {
	case int64:
		return strconv.FormatInt(value, 10), nil
	case time.Time:
		return "'" + value.Format("2006-01-02 15:04:05.999999") + "'", nil
	case []byte:
		return sqlLiteral(string(value))
	case string:
		if literalNumber.MatchString(value) {
			return value, nil
		}

		if literalText.MatchString(value) {
			return "'" + value + "'", nil
		}
	}

	return "", fmt.Errorf("cannot write %T %v as SQL", v, v)
}

// handOverRows calls fn with each row, its text as strings.
func handOverRows(rows *sql.Rows, fn func(map[string]interface{}) error) error {
	columns, err := rows.Columns()
	if err != nil {
		return err
	}

	values := make([]interface{}, len(columns))
	ptrs := make([]interface{}, len(columns))
	for i := range values {
		ptrs[i] = &values[i]
	}

	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}

		row := make(map[string]interface{}, len(columns))
		for i, col := range columns {
			if b, ok := values[i].([]byte); ok {
				row[col] = string(b)
			} else {
				row[col] = values[i]
			}
		}

		if err := fn(row); err != nil {
			return err
		}
	}

	return rows.Err()
}
