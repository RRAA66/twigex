// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

type expressionVector struct {
	Name   string                 `json:"name"`
	Source string                 `json:"source"`
	Fields map[string]interface{} `json:"fields"`
	Unset  []string               `json:"unset"`
	OK     bool                   `json:"ok"`
	Want   interface{}            `json:"want"`
}

// The vectors are shared with expressionVectors.spec.js, which runs them
// through the evaluator the screen uses.
func TestEvaluateAppExpression_SharedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/expression_vectors.json")
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}

	var vectors []expressionVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			got, ok := evaluateAppExpression(v.Source, vectorLookup(v))
			if ok != v.OK {
				t.Fatalf("ok = %v, want %v (value %#v)", ok, v.OK, got)
			}

			if ok && !vectorValueMatches(got, v.Want) {
				t.Errorf("got %#v, want %#v", got, v.Want)
			}
		})
	}
}

func vectorLookup(v expressionVector) func(string) (interface{}, bool) {
	return func(name string) (interface{}, bool) {
		if value, ok := v.Fields[name]; ok {
			if value == nil {
				return exprNull{}, true
			}

			return value, true
		}

		for _, unset := range v.Unset {
			if unset == name {
				return nil, true
			}
		}

		return nil, false
	}
}

func vectorValueMatches(got, want interface{}) bool {
	special, isSpecial := want.(map[string]interface{})
	if !isSpecial {
		return got == want
	}

	if text, ok := special["number"].(string); ok {
		n, isNumber := got.(float64)
		switch text {
		case "NaN":
			return isNumber && math.IsNaN(n)
		case "Infinity":
			return isNumber && math.IsInf(n, 1)
		}

		return isNumber && math.IsInf(n, -1)
	}

	if day, ok := special["date"].(string); ok {
		d, isDate := got.(time.Time)
		return isDate && exprResultText(d) == day
	}

	return got == nil
}

func TestEvaluateAppExpression_RefusesOversizedOrDeepSources(t *testing.T) {
	none := func(string) (interface{}, bool) { return nil, false }

	if _, ok := evaluateAppExpression("1"+strings.Repeat(" + 1", 999), none); !ok {
		t.Errorf("refused a long formula within the limit")
	}

	if _, ok := evaluateAppExpression(strings.Repeat("1 + ", 1000)+"1", none); ok {
		t.Errorf("worked out a formula over %d characters", maxExpressionLength)
	}

	if _, ok := evaluateAppExpression(strings.Repeat("(", 500)+"1"+strings.Repeat(")", 500), none); ok {
		t.Errorf("worked out a formula nested 500 deep")
	}

	if _, ok := evaluateAppExpression(strings.Repeat("-", 500)+"1", none); ok {
		t.Errorf("worked out 500 unary minuses")
	}
}

func TestAppCalculation_Expression(t *testing.T) {
	fields := []model.WorkspaceAppSectionField{{HeaderName: "qty"}, {HeaderName: "price"}, {HeaderName: "due"}, {HeaderName: "note"}}
	answers := map[string]interface{}{"qty": "3", "price": "8,50", "due": "2026-03-15", "note": nil}

	cases := []struct {
		source string
		want   string
		ok     bool
	}{
		{"[qty] * [price]", "25.5", true},
		{"[price] / 0", "", true},
		{"[due] + 3", "2026-03-18", true},
		{"[note]", "", true},
		{"IF([qty] > 2, \"many\")", "many", true},
		{"[gone] * 2", "", false},
		{"NOPE([qty])", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.source, func(t *testing.T) {
			formula := map[string]interface{}{"type": "expression", "source": tc.source}
			got, ok := appCalculation(formula, fields, answers)
			if got != tc.want || ok != tc.ok {
				t.Errorf("got %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestJSNumberString(t *testing.T) {
	cases := map[float64]string{
		24.5: "24.5", 1e21: "1e+21", 123456789012345680000: "123456789012345680000",
		0.000001: "0.000001", 1e-7: "1e-7", -1.5e-10: "-1.5e-10", 100: "100", 0.30000000000000004: "0.30000000000000004",
	}

	for n, want := range cases {
		if got := jsNumberString(n); got != want {
			t.Errorf("jsNumberString(%v) = %q, want %q", n, got, want)
		}
	}
}
