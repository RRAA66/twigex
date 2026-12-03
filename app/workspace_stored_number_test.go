// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import "testing"

func TestAlreadyStoredNumbersAreTheOnesStoringLeavesAlone(t *testing.T) {
	for _, c := range []struct {
		text, kind, want string
	}{
		{"80.65", "decimal", "80.65"}, {"16", "decimal", "16.00"}, {"0.50", "decimal", "0.50"}, {"007.50", "decimal", "7.50"},
		{"-0.00", "decimal", "0.00"}, {"-1.50", "decimal", "-1.50"}, {"1.005", "decimal", "1.01"}, {"1e2", "decimal", "100.00"},
		{"16", "number", "16"}, {"16.4", "number", "16"}, {"0", "number", "0"}, {" 12 ", "number", "12"},
	} {
		if got, ok := storedNumber(c.text, c.kind); !ok || got != c.want {
			t.Errorf("storedNumber(%q, %s) = %q, %v; want %q", c.text, c.kind, got, ok, c.want)
		}
	}
}
