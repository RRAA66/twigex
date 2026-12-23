// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import "regexp"

var sortTableNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

// LinkSortSQL is what a grid is ordered by for a link field: the first name,
// in alphabetical order, of the records the row links to. It is written
// against the table aliased as main. It is empty when either table name is
// not one the server made.
func LinkSortSQL(linkTable, parentTable string) string {
	if !sortTableNamePattern.MatchString(linkTable) || !sortTableNamePattern.MatchString(parentTable) {
		return ""
	}

	return "(SELECT MIN(parent.name) FROM `" + linkTable + "` AS link" +
		" JOIN `" + parentTable + "` AS parent ON parent.id = link.parent_table_item_id" +
		" WHERE link.table_item_id = main.id AND (parent.deleted_at IS NULL OR parent.deleted_at = 0))"
}

// FileSortSQL is what a grid is ordered by for a file field: the first name,
// in alphabetical order, of the files the row holds in it. It is empty when
// the field id is not one the server made.
func FileSortSQL(fieldID string) string {
	if !sortTableNamePattern.MatchString(fieldID) {
		return ""
	}

	return "IF(" + FileRowsSQL("'"+fieldID+"'") + ", (SELECT MIN(file.name) FROM workspace_attachments AS file" +
		" WHERE file.task_id = main.id AND file.field_id = '" + fieldID + "' AND file.deleted_at = 0), NULL)"
}

// FileRowsSQL is whether the row aliased as main holds a file in the field
// whose id fieldID gives, as SQL. Looking the row up for each row of a large
// table costs seconds; the rows with files are instead read once, and their
// ids compared as bytes, which needs no collation.
func FileRowsSQL(fieldID string) string {
	return "CAST(main.id AS BINARY) IN (SELECT CAST(file.task_id AS BINARY) FROM workspace_attachments AS file" +
		" WHERE file.field_id = " + fieldID + " AND file.deleted_at = 0)"
}
