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
