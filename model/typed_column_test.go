// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"strings"
	"testing"
)

func TestATypedColumnNameFitsTheLimitAndStaysItsFieldsOwn(t *testing.T) {
	if got := TypedColumn("amount"); got != "amount__n" {
		t.Errorf("TypedColumn(amount) = %q, want amount__n", got)
	}

	long := strings.Repeat("a", MaxIdentLength)
	other := strings.Repeat("a", MaxIdentLength-1) + "b"
	names := []string{TypedColumn(long), PlainColumn(long), TypedColumn(other), DerivedName("idx_", TypedColumn(long), "")}
	for _, name := range names {
		if len(name) > MaxIdentLength {
			t.Errorf("%q is %d characters, want at most %d", name, len(name), MaxIdentLength)
		}
	}

	if !strings.HasSuffix(names[0], TypedSuffix) || names[0] == names[2] || names[0] != TypedColumn(long) {
		t.Errorf("names %q, want each long field its own typed name, the same each time", names)
	}
}
