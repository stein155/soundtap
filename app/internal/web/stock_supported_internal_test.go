// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/update"
)

// Add speaker lists exactly the models the installers install from the ordinary package:
// the supported and the untested lane of docs/installer/versions.json, the second marked.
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
		Untested    []rule `json:"untested"`
		Supported   []rule `json:"supported"`
	}

	err = json.Unmarshal(data, &table)
	if err != nil {
		t.Fatal(err)
	}

	check := func(rules []rule, want, untested bool) {
		t.Helper()

		for _, line := range rules {
			model := line.Type
			if model == "" {
				model = "SoundTouch " + line.TypeContains
			}

			peer := stockSpeaker{ID: "", Name: "", Model: model, Module: line.ModuleType, IP: "", Untested: false}
			if peer.supported() != want {
				t.Errorf("%s (%q, module %q): supported %v, want %v", line.Model, model, line.ModuleType, !want, want)
			}

			if peer.untested() != untested {
				t.Errorf("%s (%q, module %q): untested %v", line.Model, model, line.ModuleType, !untested)
			}
		}
	}

	check(table.Unsupported, false, false)
	check(table.Preview, false, false)
	check(table.Untested, true, true)
	check(table.Supported, true, false)

	if len(table.Supported) == 0 || len(table.Untested) == 0 {
		t.Fatal("no supported or no untested rules")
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

// The list marks an untested speaker and says nothing on a tested one, and the untested one
// starts only when its own confirmation came along (ADR 0145).
func TestStockUntestedNeedsItsOwnConfirmation(t *testing.T) {
	t.Parallel()

	speaker := func(model, module string) stockSpeaker {
		peer := stockSpeaker{ID: stockBoard, Name: "", Model: model, Module: module, IP: "127.0.0.1", Untested: false}
		peer.Untested = peer.untested()

		return peer
	}

	for _, line := range []struct {
		peer     stockSpeaker
		untested bool
		device   string // the id in Bose's index the release's feed has to list
	}{
		{speaker("SoundTouch 20", "sm2"), true, "0x093B"},
		{speaker("SoundTouch 30", "sm2"), true, "0x093C"},
		{speaker("SoundTouch 30", "scm"), true, "0x0924"},
		{speaker("SoundTouch 20", "scm"), false, ""},
	} {
		model := line.peer.Model + " on " + line.peer.Module

		if device := line.peer.feedDevice(); device != line.device {
			t.Errorf("%s: feed device %q, want %q", model, device, line.device)
		}

		listed, err := json.Marshal(line.peer)
		if err != nil || strings.Contains(string(listed), `"untested":true`) != line.untested ||
			strings.Contains(string(listed), `"untested"`) != line.untested {
			t.Errorf("%s is listed as %s %v", model, listed, err)
		}

		var server Server

		asked := make(chan struct{}, 1)
		server.log = slog.New(slog.DiscardHandler)
		server.stock.found = map[string]stockSpeaker{stockBoard: line.peer}
		server.stock.scanned = time.Now()
		server.stock.feed = func(context.Context, string, func(int)) (string, error) {
			asked <- struct{}{}

			return "", io.EOF // The start ends here: nothing is asked of a speaker.
		}

		rec := stockRequest(t.Context(), &server, http.MethodPost, `{"confirm":true}`)
		if line.untested {
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"confirm_required"`) {
				t.Errorf("%s without its confirmation: %d %s", model, rec.Code, rec.Body)
			}

			if len(asked) != 0 || server.stock.job.stage != "" {
				t.Errorf("%s started without its confirmation", model)
			}

			if stockRequest(t.Context(), &server, http.MethodPost, `{"untested":true}`).Code != http.StatusBadRequest {
				t.Errorf("%s started without confirm", model)
			}

			rec = stockRequest(t.Context(), &server, http.MethodPost, `{"confirm":true,"untested":true}`)
		}

		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", model, rec.Code, rec.Body)
		}

		<-asked
		stockSettled(t, &server)
	}
}

// A newest release from before ADR 0145 gets its own reason: nothing is wrong with the
// release, it only does not install on this model yet.
func TestStockReleaseWithoutTheModel(t *testing.T) {
	t.Parallel()

	peer := stockSpeaker{ID: stockBoard, Name: "", Model: stockST20, Module: "sm2", IP: "127.0.0.1", Untested: true}

	var server Server

	server.log = slog.New(slog.DiscardHandler)
	server.stock.found = map[string]stockSpeaker{stockBoard: peer}
	server.stock.scanned = time.Now()
	server.stock.feed = func(_ context.Context, device string, _ func(int)) (string, error) {
		return "", fmt.Errorf("%w (%s)", update.ErrStockDevice, device)
	}

	rec := stockRequest(t.Context(), &server, http.MethodPost, `{"confirm":true,"untested":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(stockSettled(t, &server), `"reason":"model"`) {
		t.Errorf("%d %s, then %s", rec.Code, rec.Body, stockSettled(t, &server))
	}
}
