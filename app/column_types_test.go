// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

// columnTypes answers a table's columns as GetTableColumnTypes does, read
// from a driver that has the columns and no rows, since sql.ColumnType has no
// constructor.
func columnTypes(t *testing.T, names ...string) []*sql.ColumnType {
	t.Helper()

	registerColumnDriver.Do(func() { sql.Register("app-test-columns", columnDriver{}) })

	db, err := sql.Open("app-test-columns", strings.Join(names, ","))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	rows, err := db.Query("columns")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()

	types, err := rows.ColumnTypes()
	if err != nil {
		t.Fatalf("column types: %v", err)
	}

	return types
}

var registerColumnDriver sync.Once

type columnDriver struct{}

func (columnDriver) Open(columns string) (driver.Conn, error) {
	return columnConn(strings.Split(columns, ",")), nil
}

type columnConn []string

func (c columnConn) Prepare(string) (driver.Stmt, error) { return columnStmt(c), nil }
func (columnConn) Close() error                          { return nil }
func (columnConn) Begin() (driver.Tx, error)             { return nil, errors.New("no transactions") }

type columnStmt []string

func (columnStmt) Close() error  { return nil }
func (columnStmt) NumInput() int { return -1 }

func (columnStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("no writes")
}

func (s columnStmt) Query([]driver.Value) (driver.Rows, error) { return columnRows(s), nil }

type columnRows []string

func (r columnRows) Columns() []string       { return r }
func (columnRows) Close() error              { return nil }
func (columnRows) Next([]driver.Value) error { return io.EOF }
