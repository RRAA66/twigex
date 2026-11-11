// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"reflect"
	"testing"

	"github.com/twigex/twigex/model"
)

// A field with no "fetch from" configured must not contribute a column —
// most fields in a section have nothing to do with the linked field at all.
func TestFetchFromColsForLinkedField_IgnoresUnrelatedFields(t *testing.T) {
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "qty"},
		},
	}

	got := fetchFromColsForLinkedField(section, "product")
	if len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

// Two sibling fields fetching from the same linked field each contribute
// their own configured column, in field order.
func TestFetchFromColsForLinkedField_CollectsConfiguredFields(t *testing.T) {
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "unit_price", FetchFromField: "product", FetchFromCol: "unit_price"},
			{HeaderName: "vat", FetchFromField: "product", FetchFromCol: "tax_rate"},
			{HeaderName: "qty"},
		},
	}

	got := fetchFromColsForLinkedField(section, "product")
	want := []string{"unit_price", "tax_rate"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A field configured to fetch from a DIFFERENT linked field (elsewhere in
// the same section) must not leak its column into this one's list.
func TestFetchFromColsForLinkedField_ScopedToTheRightLinkedField(t *testing.T) {
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "supplier"},
			{HeaderName: "supplier_email", FetchFromField: "supplier", FetchFromCol: "email"},
		},
	}

	got := fetchFromColsForLinkedField(section, "product")
	if len(got) != 0 {
		t.Errorf("got %v, want none (that column belongs to the supplier field)", got)
	}
}

func TestFilterKnownColumns_DropsUnknownAndDuplicates(t *testing.T) {
	exists := map[string]bool{"unit_price": true, "tax_rate": true}
	got := filterKnownColumns([]string{"unit_price", "deleted_col", "tax_rate", "unit_price"}, exists)
	want := []string{"unit_price", "tax_rate"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
