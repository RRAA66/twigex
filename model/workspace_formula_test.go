// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFormulaSpecKeepsAnAdvancedExpression(t *testing.T) {
	sent := `{"type":"expression","source":"[c_price] * [c_qty]"}`

	var spec FormulaSpec
	if err := json.Unmarshal([]byte(sent), &spec); err != nil {
		t.Fatal(err)
	}

	stored, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}

	if string(stored) != sent {
		t.Errorf("stored %s, want %s", stored, sent)
	}
}

func TestFormulaSpecIsValid(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spec  FormulaSpec
		valid bool
	}{
		{"a function", FormulaSpec{Name: "SUM", Args: []FormulaArg{{Type: "field", Value: "c_a"}}}, true},
		{"an expression", FormulaSpec{Type: "expression", Source: "[c_a] * 2"}, true},
		{"no function", FormulaSpec{}, false},
		{"an unknown type", FormulaSpec{Type: "script", Source: "1"}, false},
		{"an empty expression", FormulaSpec{Type: "expression", Source: "  "}, false},
		{"a too long expression", FormulaSpec{Type: "expression", Source: strings.Repeat("1+", FormulaSourceMaxLength)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.spec.IsValid(); got != tc.valid {
				t.Errorf("IsValid() = %v, want %v", got, tc.valid)
			}
		})
	}
}
