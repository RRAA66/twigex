// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"testing"

	"github.com/twigex/twigex/model"
)

func TestIDNameFirstOrdersIDThenNameAheadOfTheRest(t *testing.T) {
	in := []model.WorkspaceHeaders{{Name: "name"}, {Name: "start_date"}, {Name: "id"}, {Name: "owner"}}

	var got []string
	for _, h := range idNameFirst(in) {
		got = append(got, h.Name)
	}

	want := []string{"id", "name", "start_date", "owner"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
