// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stein155/soundtap/app/internal/counters"
)

// pprof is served on an alpha image only, and only on loopback (ADR 0127).
func TestPprofOnlyOnAlphaAndLoopback(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	dir := t.TempDir()
	profile := filepath.Join(dir, "profile")

	for _, test := range []struct {
		name, firmware, profile string
		served                  bool
	}{
		{"alpha image", "1", "alpha\n", true},
		{"production image", "1", "production\n", false},
		{"no profile", "1", "", false},
		{"alpha profile off a speaker", "", "alpha\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("SOUNDTAP_FIRMWARE", test.firmware)

			_ = os.Remove(profile)
			if test.profile != "" {
				err := os.WriteFile(profile, []byte(test.profile), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			ctx := t.Context()

			addr := startPprof(ctx, "127.0.0.1:0", profile, log)
			if (addr != "") != test.served {
				t.Fatalf("served at %q, want served %v", addr, test.served)
			}

			if addr == "" {
				return
			}

			host, _, err := net.SplitHostPort(addr)
			if err != nil || !net.ParseIP(host).IsLoopback() {
				t.Fatalf("pprof listens on %s, not loopback", addr)
			}

			goroutinesURL := "http://" + addr + "/debug/pprof/goroutine?debug=1"

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, goroutinesURL, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}

			body, _ := io.ReadAll(resp.Body)

			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || len(body) == 0 {
				t.Errorf("goroutine profile: %s, %d bytes", resp.Status, len(body))
			}
		})
	}
}

func TestSoundtapdStartsCountedOnFirmwareOnly(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	starts := filepath.Join(t.TempDir(), "soundtapd-starts")

	t.Cleanup(counters.Reset)

	t.Setenv("SOUNDTAP_FIRMWARE", "")
	countSoundtapdStart(starts, log)

	_, err := os.Stat(starts)
	if err == nil {
		t.Fatal("a computer's start was counted in /run")
	}

	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	for range 3 {
		countSoundtapdStart(starts, log)
	}

	if n := counters.SoundtapdRestarts.Load(); n != 2 {
		t.Errorf("%d restarts after three starts, want 2", n)
	}
}
