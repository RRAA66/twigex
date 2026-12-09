// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/twigex/twigex/model"
)

// nameColumnRequired is what a write that hides the Name column, or leaves it
// out of a grid's columns, is refused with. Old views that already lack it
// are repaired when read.
func nameColumnRequired() *model.AppError {
	return model.NewAppError("workspace.name_column_required", http.StatusBadRequest)
}

// dropsNameColumn reports whether a grid view's order, as a client sends it,
// hides the name column or leaves it out of the columns or of headerOrder. An
// order that is not a column list is not judged here.
func dropsNameColumn(order string) bool {
	var items []map[string]interface{}
	if json.Unmarshal([]byte(order), &items) != nil || items == nil {
		return false
	}

	found := false
	for _, it := range items {
		switch it["name"] {
		case "name":
			found = true
			if it["visible"] == false {
				return true
			}
		case "headerOrder":
			if names, ok := it["value"].([]interface{}); ok && !slices.Contains(names, interface{}("name")) {
				return true
			}
		}
	}

	return !found
}

// withNameColumn returns a grid view's saved order with the name column kept:
// present, shown, and in headerOrder first, after id. The grid's sticky first
// column and row controls break without it. An order that is not a column
// list is returned as it came.
func withNameColumn(order string) string {
	var items []map[string]interface{}
	if json.Unmarshal([]byte(order), &items) != nil || items == nil {
		return order
	}

	found := false
	for _, it := range items {
		switch it["name"] {
		case "name":
			it["visible"] = true
			found = true
		case "headerOrder":
			if names, ok := it["value"].([]interface{}); ok {
				lead := []interface{}{}
				if slices.Contains(names, interface{}("id")) {
					lead = append(lead, "id")
				}

				lead = append(lead, "name")
				it["value"] = append(lead, slices.DeleteFunc(names, func(n interface{}) bool { return n == "id" || n == "name" })...)
			}
		}
	}

	if !found {
		items = slices.Insert(items, 0, map[string]interface{}{
			"name": "name", "display_name": "", "width": "150", "visible": true,
		})
	}

	out, err := json.Marshal(items)
	if err != nil {
		return order
	}

	return string(out)
}
