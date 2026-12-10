// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestAFilterTheFieldCannotTakeAnswers400(t *testing.T) {
	headers := []model.WorkspaceHeaders{{Name: "amount", HeaderType: "DECIMAL", HeaderUsage: "decimal"}}

	for _, tc := range []struct {
		filter model.Filter
		id     string
	}{
		{model.Filter{Field: "amount", Operator: "contains", Value: "1"}, "workspace.filter_operator_invalid"},
		{model.Filter{Field: "amount", Operator: "resembles", Value: "1"}, "workspace.filter_operator_invalid"},
		{model.Filter{Field: "amount", Operator: "greater_than", Value: "many"}, "workspace.filter_value_invalid"},
	} {
		bad := model.FilterPayload{FlatFilters: []model.Filter{tc.filter}}.CheckFilters(headers)
		if bad == nil {
			t.Fatalf("%+v was accepted", tc.filter)
		}

		err := filterConditionAppError(bad)
		if err.ID != tc.id || err.Status != http.StatusBadRequest || err.Values["Field"] != "amount" {
			t.Errorf("%+v answered %s %d %v, want %s 400 naming the field", tc.filter, err.ID, err.Status, err.Values, tc.id)
		}
	}
}
