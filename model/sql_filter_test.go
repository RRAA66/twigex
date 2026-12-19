// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"regexp"
	"testing"
)

func TestATypedPlainNumberIsAPlainNumberUpToItsTrailingZeros(t *testing.T) {
	plain := regexp.MustCompile(PlainNumberPattern)
	for text, want := range map[string]bool{
		"": false, "7": true, "-0.5": true, "12.34": true, "1234567890123.99": true,
		"1.500": true, "0012": true, "00000000000001": true, "-0.00": true,
		"1.234": false, "12345678901234": false, "1e3": false, " 7 ": false, "7\n": false, "1,5": false, "12.": false, "abc": false,
	} {
		if got := TypedPlain(text); got != want {
			t.Errorf("TypedPlain(%q) = %v, want %v", text, got, want)
		}

		if plain.MatchString(text) && !TypedPlain(text) {
			t.Errorf("%q is a plain number but not a typed plain one", text)
		}
	}
}
