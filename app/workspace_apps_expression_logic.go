// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"maps"
	"math"
)

// The logic functions after NOT, mirrored in expressionParser.js.

func init() {
	maps.Copy(exprFunctions, map[string]exprFunction{
		"IFS":      exprIfs,
		"XOR":      exprXor,
		"BLANK":    func([]interface{}, []*exprNode) interface{} { return nil },
		"ISNUMBER": exprIsNumber,
		"ISTEXT":   exprIsText,
		"ISERROR":  exprIsError,
	})
}

// exprIfs is IFS(test, value, test, value, ...): the value of the first
// test that holds. #VALUE! where none does, as SWITCH has no #N/A to give,
// and where a test has no value.
func exprIfs(args []interface{}, _ []*exprNode) interface{} {
	if len(args) == 0 || len(args)%2 == 1 {
		return exprValue
	}

	for i := 0; i < len(args); i += 2 {
		test, err := exprToBool(args[i])
		if err != "" {
			return err
		}

		if test {
			return args[i+1]
		}
	}

	return exprValue
}

// exprXor is whether an odd number of the values hold, a field's blank or
// text being skipped as AND and OR skip them.
func exprXor(args []interface{}, nodes []*exprNode) interface{} {
	values, err := exprLogicalsOf(args, nodes)
	if err != "" {
		return err
	}

	holding := 0
	for _, v := range values {
		if v {
			holding++
		}
	}

	return holding%2 == 1
}

// exprIsNumber is whether the value is a number, or text that reads as one;
// a date, a yes/no and a blank are not.
func exprIsNumber(args []interface{}, _ []*exprNode) interface{} {
	switch v := exprArg(args, 0).(type) {
	case float64:
		return !math.IsNaN(v)
	case string:
		return !math.IsNaN(readExprNumber(v))
	}

	return false
}

// exprIsText is whether the value is text that does not read as a number
// or a date.
func exprIsText(args []interface{}, _ []*exprNode) interface{} {
	v, isString := exprArg(args, 0).(string)
	if !isString {
		return false
	}

	_, isDate := exprAsDate(v)

	return !isDate && math.IsNaN(readExprNumber(v))
}

func exprIsError(args []interface{}, _ []*exprNode) interface{} {
	_, failed := exprArg(args, 0).(exprError)

	return failed
}
