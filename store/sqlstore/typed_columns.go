// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"

	"github.com/twigex/twigex/model"
)

// visibleColumnSQL leaves the invisible columns, which the server keeps for
// itself, out of a query of information_schema.COLUMNS.
const visibleColumnSQL = " AND EXTRA NOT LIKE '%INVISIBLE%'"

// typedSuffix ends the name of the column that holds a calculated field's
// text as a number, so a sort or a filter reads it from an index rather than
// casting the text of every row.
const typedSuffix = "__n"

// plainSuffix ends the name of the column that holds a calculated field's
// text as a number where it is a plain one, model.PlainNumberPattern, which
// a footer totals: the database works it out once a row read however many
// totals take it.
const plainSuffix = "__p"

// typedNumberPattern is the text a typed column reads as a number: a plain
// decimal, as wide as DECIMAL(65,30) holds. Anything else, blank or text, is
// NULL. It is written into the column's definition, so the backslash is
// doubled for the SQL string.
const typedNumberPattern = `^-?[0-9]{1,35}([.][0-9]{1,30})?\\z`

// plainNumberPattern is model.PlainNumberPattern as written into a column's
// definition.
var plainNumberPattern = strings.ReplaceAll(model.PlainNumberPattern, `\`, `\\`)

// maxTypedIndexes is the most typed columns of one table that are indexed,
// so the table's indexes stay well under the 64 a table may have.
const maxTypedIndexes = 40

// maxTableIndexes is how many indexes a table may have before no more typed
// columns are indexed.
const maxTableIndexes = 60

// ddlWait is how long, in seconds, adding a typed column or an index waits
// for a query reading the table; one that waits longer is tried again later
// rather than holding up the table's writes behind it.
const ddlWait = 5

// typedSet is the fields of a table that have a typed column, and those that
// have a plain one.
type typedSet struct {
	number, plain map[string]bool
}

// TypedColumns names the fields of a table that have a typed column.
func (w *workspaceRepository) TypedColumns(ctx context.Context, tableName string) (map[string]bool, error) {
	typed, err := w.typedColumnsOf(ctx, w.Db, tableName)

	return typed.number, err
}

// typedColumnsOf is kept until EnsureTypedColumns adds a column.
func (w *workspaceRepository) typedColumnsOf(ctx context.Context, db querier, tableName string) (typedSet, error) {
	if kept, ok := w.typedColumns.Load(tableName); ok {
		return kept.(typedSet), nil
	}

	typed := typedSet{number: map[string]bool{}, plain: map[string]bool{}}
	rows, err := db.QueryContext(ctx, `SELECT COLUMN_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND (COLUMN_NAME LIKE ? OR COLUMN_NAME LIKE ?)`,
		tableName, "%"+likeEscaper.Replace(typedSuffix), "%"+likeEscaper.Replace(plainSuffix))
	if err != nil {
		return typed, err
	}

	defer rows.Close()

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return typed, err
		}

		if field, ok := strings.CutSuffix(name, typedSuffix); ok {
			typed.number[field] = true
		} else {
			typed.plain[strings.TrimSuffix(name, plainSuffix)] = true
		}
	}

	if err := rows.Err(); err != nil {
		return typed, err
	}

	w.typedColumns.Store(tableName, typed)

	return typed, nil
}

// EnsureTypedColumns gives each of fields that is a column of the table a
// typed and a plain column, invisible to SELECT *, and indexes the typed one
// while the table has room. They are made without copying the table or
// stopping its writes.
func (w *workspaceRepository) EnsureTypedColumns(ctx context.Context, tableName string, fields []string) (err error) {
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

	conn, release, err := w.ddlConn(ctx)
	if err != nil {
		return err
	}

	defer release()

	added := false
	defer func() {
		if added {
			err = errors.Join(err, w.staleTotalsTx(ctx, w.Db, tableName))
		}
	}()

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

		for _, c := range []struct{ name, kind, pattern string }{
			{typed, "DECIMAL(65,30)", typedNumberPattern},
			{field + plainSuffix, "DECIMAL(15,2)", plainNumberPattern},
		} {
			if columns[c.name] {
				continue
			}

			add := fmt.Sprintf("ALTER TABLE %s ADD COLUMN `%s` %s AS (CASE WHEN `%s` REGEXP '%s' THEN CAST(`%s` AS %s) END) VIRTUAL INVISIBLE",
				table, c.name, c.kind, field, c.pattern, field, c.kind)
			if err := ignoreDuplicate(execEither(ctx, conn, add+", ALGORITHM=INSTANT", add+", ALGORITHM=INPLACE, LOCK=NONE")); err != nil {
				return fmt.Errorf("typed column of %s: %w", field, err)
			}

			columns[c.name] = true
			added = true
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

// ddlConn is a connection whose DDL waits at most ddlWait seconds for the
// table. release puts the server's wait back before the connection returns to
// the pool, or drops the connection where it cannot.
func (w *workspaceRepository) ddlConn(ctx context.Context) (*sql.Conn, func(), error) {
	conn, err := w.Db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}

	if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET SESSION lock_wait_timeout = %d", ddlWait)); err != nil {
		conn.Close()
		return nil, nil, err
	}

	release := func() {
		if _, err := conn.ExecContext(context.WithoutCancel(ctx), "SET SESSION lock_wait_timeout = DEFAULT"); err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}

		conn.Close()
	}

	return conn, release, nil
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
