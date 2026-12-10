// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"reflect"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestFetchFromColsForLinkedField_IgnoresUnrelatedFields(t *testing.T) {
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "qty"},
		},
	}

	got := fetchFromColsForLinkedField(section, "product", nil)
	if len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

func TestFetchFromColsForLinkedField_CollectsConfiguredFields(t *testing.T) {
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "unit_price", FetchFromField: "product", FetchFromCol: "unit_price"},
			{HeaderName: "vat", FetchFromField: "product", FetchFromCol: "tax_rate"},
			{HeaderName: "qty"},
		},
	}

	got := fetchFromColsForLinkedField(section, "product", nil)
	want := []string{"unit_price", "tax_rate"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestFetchFromColsForLinkedField_ScopedToTheRightLinkedField(t *testing.T) {
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "supplier"},
			{HeaderName: "supplier_email", FetchFromField: "supplier", FetchFromCol: "email"},
		},
	}

	got := fetchFromColsForLinkedField(section, "product", nil)
	if len(got) != 0 {
		t.Errorf("got %v, want none (that column belongs to the supplier field)", got)
	}
}

func TestFetchFromColsForLinkedField_LeavesOutColumnsTheRoleHides(t *testing.T) {
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "unit_price", FetchFromField: "product", FetchFromCol: "unit_price"},
			{HeaderName: "cost", FetchFromField: "product", FetchFromCol: "purchase_price"},
		},
	}

	got := fetchFromColsForLinkedField(section, "product", map[string]bool{"purchase_price": true})
	if want := []string{"unit_price"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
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

// A lookup in the section shows the picked record's field before the save,
// so the picker gives it with the record, unless the role hides it.
func TestFetchFromColsForLinkedField_GivesTheFieldsTheSectionsLookupsRead(t *testing.T) {
	lookup := func(link, source string) map[string]any {
		return map[string]any{"type": "rollup", "name": "ROLLUP", "args": []any{
			map[string]any{"type": "table", "value": "t-products"}, map[string]any{"type": "link", "value": link},
			map[string]any{"type": "source", "value": source}, map[string]any{"type": "op", "value": "LOOKUP"},
		}}
	}
	section := model.WorkspaceAppSection{
		Fields: []model.WorkspaceAppSectionField{
			{HeaderName: "product"},
			{HeaderName: "unit", FieldType: "calculations", Formula: lookup("product", "price")},
			{HeaderName: "cost", FieldType: "calculations", Formula: lookup("product", "purchase_price")},
			{HeaderName: "email", FieldType: "calculations", Formula: lookup("supplier", "email")},
		},
	}

	got := fetchFromColsForLinkedField(section, "product", map[string]bool{"purchase_price": true})
	if want := []string{"price"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
