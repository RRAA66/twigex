// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"slices"
)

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
