// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stein155/soundtap/app/internal/hw/model"
)

func TestMain(m *testing.M) {
	// Every httptest server's Close drops the idle connections of http.DefaultTransport, which
	// the probes here (watchdog, boot confirm, DACP) and their tests share through
	// http.DefaultClient: one test's Close broke another's request in flight. Behind a type
	// without CloseIdleConnections, a Close leaves them alone.
	http.DefaultTransport = struct{ http.RoundTripper }{http.DefaultTransport}

	m.Run()
}

// The speaker reports this device and this build, never a stock speaker's identity:
// the MQTT bridge publishes Software as the device's sw_version.
func TestNewSpeakerReportsThisDeviceAndBuild(t *testing.T) {
	t.Parallel()

	opt := options{
		listen: "", home: t.TempDir(), deviceID: "A0B1C2D3E4F5", name: "",
		noAudio: false, dev: false, printIdentity: false, printOSAPI: false,
	}
	st20 := model.Named(model.ST20)
	speaker := newSpeaker(opt, &st20, "app-v1.2.3", "Keuken", slog.New(slog.DiscardHandler))

	info, err := speaker.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if info.DeviceID != "A0B1C2D3E4F5" || info.Name != "Keuken" || info.Type != "SoundTouch 20" ||
		info.Software != "1.2.3" {
		t.Fatalf("info = %+v, want this device, name, model and app version", info)
	}
	// The address comes from maintainIP once the network has one, not from a default.
	if info.IP != "" {
		t.Fatalf("IP before the network reported one = %q, want empty", info.IP)
	}
}
