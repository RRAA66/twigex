// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"strconv"
	"strings"
)

// Must match the frontend's toNumber: anything unparseable counts as 0.
func toFloatValue(v interface{}) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case string:
		cleaned := strings.ReplaceAll(val, ",", ".")
		var kept []rune
		for _, r := range cleaned {
			if (r >= '0' && r <= '9') || r == '.' || r == '-' {
				kept = append(kept, r)
			}
		}

		f, err := strconv.ParseFloat(string(kept), 64)
		if err != nil {
			return 0
		}

		return f
	default:
		return 0
	}
}

// Must match reduceAggregateValues in appSectionSync.js, or the preview and
// the saved total disagree.
func reduceAggregateValues(op string, values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	switch op {
	case "AVERAGE":
		var sum float64
		for _, v := range values {
			sum += v
		}

		return sum / float64(len(values))
	case "MIN":
		min := values[0]
		for _, v := range values[1:] {
			if v < min {
				min = v
			}
		}

		return min
	case "MAX":
		max := values[0]
		for _, v := range values[1:] {
			if v > max {
				max = v
			}
		}

		return max
	default:
		var sum float64
		for _, v := range values {
			sum += v
		}

		return sum
	}
}
