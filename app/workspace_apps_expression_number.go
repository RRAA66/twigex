// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"maps"
	"math"
	"slices"
	"time"
)

// The number functions after SQRT, mirrored in expressionParser.js. Powers
// and logarithms are cut to 15 digits, where the browser's and Go's can
// differ in the last.

func init() {
	maps.Copy(exprFunctions, map[string]exprFunction{
		"EXP":    exprExp,
		"LN":     exprLn,
		"LOG":    exprLog,
		"LOG10":  exprLog10,
		"SIGN":   exprSign,
		"TRUNC":  exprRoundFn("down"),
		"EVEN":   exprEvenOdd(false),
		"ODD":    exprEvenOdd(true),
		"PI":     func([]interface{}, []*exprNode) interface{} { return math.Pi },
		"MEDIAN": exprMedian,
		"COUNT":  exprCount,
		"COUNTA": exprCountA,
	})
}

func exprExp(args []interface{}, _ []*exprNode) interface{} {
	n, err := exprToNum(exprArg(args, 0))
	if err != "" {
		return err
	}

	return exprFinite(exprPrecision15(math.Exp(n)))
}

func exprLn(args []interface{}, _ []*exprNode) interface{} {
	n, err := exprToNum(exprArg(args, 0))
	if err != "" {
		return err
	}

	if n <= 0 {
		return exprNum
	}

	return exprFinite(exprPrecision15(math.Log(n)))
}

// exprLog is LOG(number, base), the base being 10 when left out. A base of 1
// is #DIV/0!.
func exprLog(args []interface{}, _ []*exprNode) interface{} {
	n, errN := exprToNum(exprArg(args, 0))
	base, errBase := 10.0, exprError("")
	if exprArg(args, 1) != nil {
		base, errBase = exprToNum(args[1])
	}

	if err := firstExprError(errN, errBase); err != "" {
		return err
	}

	if n <= 0 || base <= 0 {
		return exprNum
	}

	if base == 1 {
		return exprDiv0
	}

	return exprFinite(exprPrecision15(math.Log(n) / math.Log(base)))
}

func exprLog10(args []interface{}, _ []*exprNode) interface{} {
	n, err := exprToNum(exprArg(args, 0))
	if err != "" {
		return err
	}

	if n <= 0 {
		return exprNum
	}

	return exprFinite(exprPrecision15(math.Log(n) / math.Ln10))
}

func exprSign(args []interface{}, _ []*exprNode) interface{} {
	n, err := exprToNum(exprArg(args, 0))
	if err != "" {
		return err
	}

	switch {
	case n > 0:
		return 1.0
	case n < 0:
		return -1.0
	}

	return 0.0
}

// exprEvenOdd rounds away from zero to the next even or odd whole number.
func exprEvenOdd(odd bool) exprFunction {
	return func(args []interface{}, _ []*exprNode) interface{} {
		n, err := exprToNum(exprArg(args, 0))
		if err != "" {
			return err
		}

		abs := math.Abs(exprPrecision15(n))
		r := math.Ceil(abs/2) * 2
		if odd {
			r = math.Ceil(abs)
			if math.Mod(r, 2) == 0 {
				r++
			}
		}

		if n < 0 {
			r = -r
		}

		return exprFinite(r)
	}
}

// exprMedian is the middle of the numbers, or the mean of the two middle
// ones; #NUM! where there are none.
func exprMedian(args []interface{}, nodes []*exprNode) interface{} {
	nums, err := exprNumbersOf(args, nodes)
	if err != "" {
		return err
	}

	if len(nums) == 0 {
		return exprNum
	}

	slices.Sort(nums)
	mid := len(nums) / 2
	if len(nums)%2 == 1 {
		return nums[mid]
	}

	return (nums[mid-1] + nums[mid]) / 2
}

// exprCount counts the arguments that are numbers or dates, a number as text
// being one; a yes/no, an error and a blank are not.
func exprCount(args []interface{}, _ []*exprNode) interface{} {
	count := 0.0
	for _, a := range args {
		switch v := a.(type) {
		case float64, time.Time:
			count++
		case string:
			if _, isDate := exprAsDate(v); isDate || !math.IsNaN(readExprNumber(v)) {
				count++
			}
		}
	}

	return count
}

// exprCountA counts the arguments that are not blank, an error and an empty
// text written in the formula included.
func exprCountA(args []interface{}, _ []*exprNode) interface{} {
	count := 0.0
	for _, a := range args {
		if a != nil {
			count++
		}
	}

	return count
}
