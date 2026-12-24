// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/scenes"
)

// neverAnswers is a speaker that takes a request and then says nothing, until the caller
// gives up.
type neverAnswers struct{}

func (neverAnswers) RoundTrip(req *http.Request) (*http.Response, error) {
	<-req.Context().Done()

	return nil, fmt.Errorf("no answer: %w", req.Context().Err())
}

// A speaker that takes the scenes and never answers does not hold the exchange for good:
// the round ends, and that speaker is asked again at the next one.
func TestASpeakerThatNeverAnswersDoesNotHoldTheScenes(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		srv := testServer()
		srv.log = quiet()
		srv.scenes = scenes.Open(filepath.Join(t.TempDir(), "scenes.json"))
		srv.scenesNews = make(chan struct{}, 1)
		srv.peerNet.invite = &http.Client{Transport: neverAnswers{}}

		srv.SetDevice(Device{
			ID: "bedroom", IP: "192.168.1.20", Port: 80, Name: "", Model: "", Firmware: "",
			Departure: false, Capabilities: nil,
		})

		base := srv.peerAddress("bedroom")

		srv.devices.mu.Lock()
		srv.devices.by["bedroom"].verified = base
		srv.devices.mu.Unlock()

		told := map[string]uint64{}
		start := time.Now()

		srv.syncScenes(t.Context(), told)

		if took := time.Since(start); took < peerTimeout || took > peerTimeout+time.Second {
			t.Errorf("the round took %v", took)
		}

		if _, heard := told["bedroom"]; heard {
			t.Errorf("a speaker that did not answer counts as told: %v", told)
		}
	})
}
