// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"fmt"
	"hash/fnv"
)

// MaxIdentLength is the most characters MySQL takes in a column or index name.
const MaxIdentLength = 64

// TypedSuffix ends the name of every typed column, TypedColumn.
const TypedSuffix = "__n"

// TypedColumn names the column that holds a calculated field's text as a
// number, so a sort or a filter reads it from an index rather than casting
// the text of every row.
func TypedColumn(field string) string {
	return DerivedName("", field, TypedSuffix)
}

// PlainColumn names the column that holds a calculated field's text as a
// number where it is a plain one, PlainNumberPattern, which a footer totals.
func PlainColumn(field string) string {
	return DerivedName("", field, "__p")
}

// DerivedName is prefix, base and suffix together. Where that is longer than
// a name may be, base is cut and a hash of the whole of it added, so each
// base keeps a name of its own.
func DerivedName(prefix, base, suffix string) string {
	name := prefix + base + suffix
	if len(name) <= MaxIdentLength {
		return name
	}

	h := fnv.New64a()
	h.Write([]byte(base))
	tag := fmt.Sprintf("_%016x", h.Sum64())

	return prefix + base[:MaxIdentLength-len(prefix)-len(tag)-len(suffix)] + tag + suffix
}
