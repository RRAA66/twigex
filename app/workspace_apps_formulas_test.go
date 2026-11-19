// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import "testing"

func formula(name string, args ...map[string]interface{}) map[string]interface{} {
	list := make([]interface{}, len(args))
	for i, a := range args {
		list[i] = a
	}

	return map[string]interface{}{"name": name, "args": list}
}

func fieldArg(name string) map[string]interface{} {
	return map[string]interface{}{"type": "field", "value": name}
}

func constArg(value string) map[string]interface{} {
	return map[string]interface{}{"type": "const", "value": value}
}

func TestAppCalculation(t *testing.T) {
	answers := map[string]interface{}{"qty": "2", "price": "10,5", "note": "  a  b ", "empty": ""}

	cases := []struct {
		name    string
		formula interface{}
		want    string
		ok      bool
	}{
		{"sum of fields", formula("SUM", fieldArg("qty"), fieldArg("price")), "12.5", true},
		{"product of fields", formula("PRODUCT", fieldArg("qty"), fieldArg("price")), "21", true},
		{"min of no numbers", formula("MIN", fieldArg("empty")), "", true},
		{"sum of no numbers", formula("SUM", fieldArg("empty")), "0", true},
		{"aggregate over no fields is typed in the grid", formula("SUM"), "", false},
		{"round half up", formula("ROUND", constArg("2.345"), constArg("2")), "2.35", true},
		{"round a negative half up", formula("ROUND", constArg("-2.5")), "-2", true},
		{"tax total", formula("TAX_TOTAL", constArg("2"), constArg("100"), constArg("20")), "240", true},
		{"if", formula("IF", fieldArg("empty"), constArg("yes"), constArg("no")), "no", true},
		{"concatenate", formula("CONCATENATE", fieldArg("qty"), constArg("'x'")), "2x", true},
		{"trim", formula("TRIM", fieldArg("note")), "a b", true},
		{"left of a missing count", formula("LEFT", constArg("abc")), "a", true},
		{"date functions are left to the grid", formula("TODAY"), "", false},
		{"expression naming no field of the section", map[string]interface{}{"type": "expression", "source": "[qty] * 2"}, "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := appCalculation(tc.formula, nil, answers)
			if got != tc.want || ok != tc.ok {
				t.Errorf("got %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
