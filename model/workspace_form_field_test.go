// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import "testing"

func TestDescribeFormFieldTellsASingleLinkFromAList(t *testing.T) {
	meta := &TableHeaderMeta{
		Fields: map[string]WorkspaceFieldData{
			"customer": {Name: "customer", FieldType: "link"},
			"contacts": {Name: "contacts", FieldType: "link"},
		},
		Links:            map[string]string{"customer": "j1", "contacts": "j2"},
		LinkedTables:     map[string]LinkedTableMeta{"j1": {ParentTableID: "t2"}, "j2": {ParentTableID: "t3"}},
		SingleLinkFields: map[string]bool{"customer": true},
	}

	single := WorkspaceFormField{HeaderName: "customer"}
	list := WorkspaceFormField{HeaderName: "contacts"}

	if !meta.DescribeFormField("t1", &single) || !meta.DescribeFormField("t1", &list) {
		t.Fatal("expected both fields to be described")
	}

	if !single.SingleLink {
		t.Error("expected the customer field to link one record")
	}

	if list.SingleLink {
		t.Error("expected the contacts field to link a list")
	}
}
