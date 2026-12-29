// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

// toFloatValue is formulaNumber with 0 for what does not read as a number,
// as toNumber(v) || 0 is in the browser.
func toFloatValue(v interface{}) float64 {
	n, ok := formulaNumber(v)
	if !ok {
		return 0
	}

	return n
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
