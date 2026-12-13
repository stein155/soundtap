// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco

import (
	"slices"
	"testing"

	"github.com/stein155/soundtap/app/internal/wpactrl/wpactrltest"
)

func TestBroadcastOnlyRejoin(t *testing.T) {
	t.Parallel()

	const (
		gateway  = "192.0.2.1"
		missing  = "192.0.2.1 0x1 0x0 00:00:00:00:00:00 * wlan0\n"
		wired    = "192.0.2.1 0x1 0x0 00:00:00:00:00:00 * eth0\n"
		resolved = "192.0.2.1 0x1 0x2 02:00:00:00:00:01 * wlan0\n"
		peer     = "192.0.2.2 0x1 0x2 02:00:00:00:00:02 * wlan0\n"
	)

	var watch gatewayWatch

	for _, known := range []string{resolved, missing + peer} {
		var healthy gatewayWatch
		for i, arp := range []string{missing, missing, known, missing, missing, missing, missing} {
			if healthy.rejoin(gateway, uint64(i+1), arp) {
				t.Fatal("a speaker that already reached a neighbour must keep its association")
			}
		}
	}

	samples := []string{missing, missing, wired, missing, missing, "", missing, missing}
	for i, arp := range samples {
		if watch.rejoin(gateway, uint64(i+1), arp) {
			t.Fatalf("rejoin at check %d", i)
		}
	}

	if watch.rejoin(gateway, 8, missing) {
		t.Fatal("no incoming frames: leave the wedge to the LAN watch")
	}

	for i := range 10 {
		if watch.rejoin(gateway, uint64(i+11), missing) != (i == 2) {
			t.Fatalf("want a single rejoin on the third consecutive failure, check %d", i)
		}
	}
}

//nolint:paralleltest // ShortDir sets the process-wide control socket directory.
func TestRejoinStation(t *testing.T) {
	dir := wpactrltest.ShortDir(t)
	srv := wpactrltest.Listen(t, dir, "wlan0", func(cmd string) string {
		if cmd == "STATUS" {
			return "wpa_state=COMPLETED\nip_address=192.0.2.3\n"
		}

		return "OK\n"
	})

	err := rejoinStation(srv.Path)
	if err != nil {
		t.Fatal(err)
	}

	if got := srv.Commands(); !slices.Equal(got, []string{"STATUS", "DISCONNECT", "RECONNECT"}) {
		t.Fatalf("rejoin commands %q", got)
	}
}
