// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func inRiga(t *testing.T) {
	riga, err := time.LoadLocation("Europe/Riga")
	if err != nil {
		t.Fatalf("load timezone: %v", err)
	}

	was := time.Local
	time.Local = riga
	t.Cleanup(func() { time.Local = was })
}

// The vectors are shared with frontend/src/utils/projects/__tests__/simpleCalcVectors.spec.js.
func TestAppCalculationWorksTheDateAndJoinFunctionsOutAsAdvancedDoes(t *testing.T) {
	inRiga(t)

	raw, err := os.ReadFile("testdata/simple_calc_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []struct {
		Name    string                 `json:"name"`
		Formula map[string]interface{} `json:"formula"`
		Row     map[string]interface{} `json:"row"`
		Want    string                 `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			got, ok := appCalculation(v.Formula, nil, v.Row)
			if !ok || got != v.Want {
				t.Errorf("got %q, %v; want %q, true", got, ok, v.Want)
			}
		})
	}
}
