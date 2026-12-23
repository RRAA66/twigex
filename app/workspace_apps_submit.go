// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"math/big"
	"strconv"
	"strings"
)

// appOptionNames reads select options by their id, each once a submission.
func (a *App) appOptionNames(ctx context.Context) func(linkedID, id string) (string, bool) {
	seen := map[string]string{}

	return func(linkedID, id string) (string, bool) {
		key := linkedID + "/" + id
		if name, ok := seen[key]; ok {
			return name, true
		}

		options, err := a.Store.Workspace.GetSingleSelectOptions(ctx, linkedID, []string{id})
		if err != nil || options[id] == nil {
			return "", false
		}

		seen[key] = options[id].Name
		return seen[key], true
	}
}

// storedNumber is value as its column keeps it: a number field has no
// decimals and a decimal field two, rounded half away from zero.
func storedNumber(value interface{}, fieldType string) (string, bool) {
	var text string
	switch v := value.(type) {
	case string:
		text = strings.TrimSpace(v)
	case float64:
		text = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return "", false
	}

	places := 2
	if fieldType == "number" {
		places = 0
	}

	if alreadyStored(text, places) {
		return text, true
	}

	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return "", false
	}

	return r.FloatString(places), true
}

// alreadyStored is whether text is a plain number with exactly places
// decimals, which storing leaves as it is. A column read back from the
// database is, so a table's rows need not each be worked out as a fraction.
func alreadyStored(text string, places int) bool {
	whole, fraction, hasPoint := strings.Cut(text, ".")
	if hasPoint != (places > 0) || len(fraction) != places || whole == "" {
		return false
	}

	if len(whole) > 1 && whole[0] == '0' {
		return false
	}

	for _, part := range []string{whole, fraction} {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}

	return true
}
