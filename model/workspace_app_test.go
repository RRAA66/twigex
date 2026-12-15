// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkspaceAppSection_HasNoLevel(t *testing.T) {
	var s WorkspaceAppSection
	if err := json.Unmarshal([]byte(`{"id":"s1","perm_level":3}`), &s); err != nil {
		t.Fatal(err)
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "perm_level") {
		t.Errorf("section JSON = %s, want no perm_level", out)
	}
}

func TestAppPermission_HasNoLevel(t *testing.T) {
	var p AppPermission
	if err := json.Unmarshal([]byte(`{"app_id":"a1","action":"view","level":3}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.Level != 0 {
		t.Errorf("level = %d, want the sent level ignored", p.Level)
	}

	out, err := json.Marshal(AppPermission{AppID: "a1", Action: "view", Level: 3})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), `"level"`) {
		t.Errorf("permission JSON = %s, want no level", out)
	}
}
