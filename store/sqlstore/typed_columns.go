// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// visibleColumnSQL leaves the invisible columns, which the server keeps for
// itself, out of a query of information_schema.COLUMNS.
const visibleColumnSQL = " AND EXTRA NOT LIKE '%INVISIBLE%'"

// typedSuffix ends the name of the column that holds a calculated field's
// text as a number, so a sort, a filter or a total reads it from an index
// rather than casting the text of every row.
const typedSuffix = "__n"

// typedNumberPattern is the text a typed column reads as a number: a plain
// decimal, as wide as DECIMAL(65,30) holds. Anything else, blank or text, is
// NULL. It is written into the column's definition, so the backslash is
// doubled for the SQL string.
const typedNumberPattern = `^-?[0-9]{1,35}([.][0-9]{1,30})?\\z`

// maxTypedIndexes is the most typed columns of one table that are indexed,
// so the table's indexes stay well under the 64 a table may have.
const maxTypedIndexes = 40

// maxTableIndexes is how many indexes a table may have before no more typed
// columns are indexed.
const maxTableIndexes = 60

// typedDDLWait is how long, in seconds, adding a typed column or its index
// waits for a query reading the table; one that waits longer is tried again
// later rather than holding up the table's writes behind it.
const typedDDLWait = 5

// typedPlainSQL is whether a typed column's text is a plain number as
// model.PlainNumberPattern has it, at most 13 digits before the point and 2
// after, worked out from the typed column and the text's length rather than
// a second regular expression.
func typedPlainSQL(col string) string {
	typed := col[:len(col)-1] + typedSuffix + "`"

	return "(" + typed + " IS NOT NULL AND CHAR_LENGTH(SUBSTRING_INDEX(TRIM(LEADING '-' FROM " + col + "), '.', 1)) <= 13" +
		" AND CHAR_LENGTH(" + col + ") - CHAR_LENGTH(SUBSTRING_INDEX(" + col + ", '.', 1)) <= 3)"
}

// TypedColumns names the fields of a table that have a typed column. It is
// kept until EnsureTypedColumns adds one.
func (w *workspaceRepository) TypedColumns(ctx context.Context, tableName string) (map[string]bool, error) {
	if kept, ok := w.typedColumns.Load(tableName); ok {
		return kept.(map[string]bool), nil
	}

	rows, err := w.Db.QueryContext(ctx, `SELECT COLUMN_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME LIKE ?`, tableName, "%"+likeEscaper.Replace(typedSuffix))
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	typed := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}

		typed[strings.TrimSuffix(name, typedSuffix)] = true
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	w.typedColumns.Store(tableName, typed)

	return typed, nil
}

// EnsureTypedColumns gives each of fields that is a column of the table a
// typed column, invisible to SELECT *, and indexes it while the table has
// room. Both are made without copying the table or stopping its writes.
func (w *workspaceRepository) EnsureTypedColumns(ctx context.Context, tableName string, fields []string) error {
	table, err := quoteIdent(tableName)
	if err != nil {
		return err
	}

	if err := checkIdents(fields...); err != nil {
		return err
	}

	defer w.typedColumns.Delete(tableName)

	columns, err := w.columnSet(ctx, tableName)
	if err != nil {
		return err
	}

	indexes, err := w.indexedColumns(ctx, tableName)
	if err != nil {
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

	typedIndexes := 0
	for column := range indexes.first {
		if strings.HasSuffix(column, typedSuffix) {
			typedIndexes++
		}
	}

	for _, field := range fields {
		typed := field + typedSuffix
		if !columns[field] {
			continue
		}

		if !columns[typed] {
			add := fmt.Sprintf("ALTER TABLE %s ADD COLUMN `%s` DECIMAL(65,30) AS (CASE WHEN `%s` REGEXP '%s' THEN CAST(`%s` AS DECIMAL(65,30)) END) VIRTUAL INVISIBLE",
				table, typed, field, typedNumberPattern, field)
			if err := ignoreDuplicate(execEither(ctx, conn, add+", ALGORITHM=INSTANT", add+", ALGORITHM=INPLACE, LOCK=NONE")); err != nil {
				return fmt.Errorf("typed column of %s: %w", field, err)
			}

			columns[typed] = true
		}

		if indexes.first[typed] || typedIndexes >= maxTypedIndexes || indexes.count >= maxTableIndexes {
			continue
		}

		index := fmt.Sprintf("ALTER TABLE %s ADD INDEX `idx_%s` (`%s`), ALGORITHM=INPLACE, LOCK=NONE", table, typed, typed)
		if err := ignoreDuplicate(execEither(ctx, conn, index)); err != nil {
			return fmt.Errorf("index of the typed column of %s: %w", field, err)
		}

		indexes.first[typed] = true
		indexes.count++
		typedIndexes++
	}

	return nil
}

// execEither runs the first statement the server takes: an ALGORITHM a
// server does not support is refused before anything changes.
func execEither(ctx context.Context, conn *sql.Conn, statements ...string) error {
	var err error
	for _, statement := range statements {
		if _, err = conn.ExecContext(ctx, statement); err == nil || !algorithmRefused(err) {
			return err
		}
	}

	return err
}

func algorithmRefused(err error) bool {
	var my *mysql.MySQLError

	return errors.As(err, &my) && (my.Number == 1845 || my.Number == 1846)
}

func ignoreDuplicate(err error) error {
	var my *mysql.MySQLError
	if errors.As(err, &my) && (my.Number == 1060 || my.Number == 1061) {
		return nil
	}

	return err
}

func (w *workspaceRepository) columnSet(ctx context.Context, tableName string) (map[string]bool, error) {
	names, err := w.allColumnNames(ctx, tableName)
	if err != nil {
		return nil, err
	}

	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}

	return set, nil
}

type typedIndexScan struct {
	// first holds the columns an index starts with.
	first map[string]bool
	count int
}

func (w *workspaceRepository) indexedColumns(ctx context.Context, tableName string) (typedIndexScan, error) {
	indexes := typedIndexScan{first: map[string]bool{}}
	rows, err := w.Db.QueryContext(ctx, `SELECT INDEX_NAME, COLUMN_NAME, SEQ_IN_INDEX FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`, tableName)
	if err != nil {
		return indexes, err
	}

	defer rows.Close()

	names := map[string]bool{}
	for rows.Next() {
		var index, column string
		var seq int
		if err := rows.Scan(&index, &column, &seq); err != nil {
			return indexes, err
		}

		names[index] = true
		if seq == 1 {
			indexes.first[column] = true
		}
	}

	indexes.count = len(names)

	return indexes, rows.Err()
}
