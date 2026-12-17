// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"testing"
)

// Add speaker lists exactly the models the installers install without the
// preview confirmation: the supported lane of docs/installer/versions.json.
func TestStockSupportedFollowsVersions(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("../../../docs/installer/versions.json")
	if err != nil {
		t.Fatal(err)
	}

	type rule struct {
		Model        string `json:"model"`
		Type         string `json:"type"`
		TypeContains string `json:"typeContains"`
		ModuleType   string `json:"moduleType"`
	}

	var table struct {
		Unsupported []rule `json:"unsupported"`
		Preview     []rule `json:"preview"`
		Supported   []rule `json:"supported"`
	}

	err = json.Unmarshal(data, &table)
	if err != nil {
		t.Fatal(err)
	}

	check := func(rules []rule, want bool) {
		t.Helper()

		for _, line := range rules {
			model := line.Type
			if model == "" {
				model = "SoundTouch " + line.TypeContains
			}

			peer := stockSpeaker{ID: "", Name: "", Model: model, Module: line.ModuleType, IP: ""}
			if peer.supported() != want {
				t.Errorf("%s (%q, module %q): supported %v, want %v", line.Model, model, line.ModuleType, !want, want)
			}
		}
	}

	check(table.Unsupported, false)
	check(table.Preview, false)
	check(table.Supported, true)

	if len(table.Supported) == 0 {
		t.Fatal("no supported rules")
	}
}

// The /info reply of a stock SoundTouch 300 on Bose 27.0.6.
func TestStockSupportedSoundTouch300(t *testing.T) {
	t.Parallel()

	var peer stockSpeaker

	err := xml.Unmarshal([]byte(`<info deviceID="A0F6FD000001"><name>Living room</name><type>SoundTouch 300</type>`+
		`<moduleType>scm</moduleType></info>`), &peer)
	if err != nil || !peer.supported() {
		t.Fatalf("%+v %v", peer, err)
	}
}
