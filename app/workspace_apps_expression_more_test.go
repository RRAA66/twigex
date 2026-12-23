// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import "testing"

// Only a calculation that reads NOW or TODAY is read when shown; one that
// merely uses a date function on its row's fields is stored by a save.
func TestDateFunctionsReadTheClockOnlyThroughNowAndToday(t *testing.T) {
	cases := map[string]bool{
		"IS_BEFORE([a], [b])":                     false,
		"IS_BEFORE(TODAY(), [b])":                 true,
		`DATETIME_DIFF(NOW(), [a], "days")`:       true,
		`DATETIME_DIFF([b], [a], "days")`:         false,
		"EDATE([a], 1)":                           false,
		"EOMONTH(TODAY(), 0)":                     true,
		`DATETIME_FORMAT([a], "YYYY")`:            false,
		`IFS(IS_AFTER([a], NOW()), 1, TRUE(), 2)`: true,
		"WEEKNUM([a]) + HOUR([b])":                false,
	}

	for source, want := range cases {
		ast, ok := parseAppExpression(source)
		if !ok {
			t.Fatalf("%s did not parse", source)
		}

		calc := tableCalculation{spec: appFormula{Type: "expression"}, ast: ast}
		if got := calc.readsTheClock(); got != want {
			t.Errorf("%s reads the clock = %v, want %v", source, got, want)
		}
	}
}
