// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/wpactrl"
)

const stationPort = "wlan0"

// A DHCP lease and growing RX can both come from broadcasts. If even the gateway
// stays unresolved while frames arrive, try one clean departure and fresh join.
// Keep this separate from the wedge counter: losing the gateway must never put
// a working radio into a loop of disconnects.
type gatewayWatch struct {
	gateway  string
	misses   int
	lastRX   uint64
	finished bool
}

func gatewayCheck(log *slog.Logger) func() bool {
	var watch gatewayWatch

	return func() bool {
		gateway, dev := defaultGateway("/proc/net/route")
		if gateway == "" || usbID(lanNetdev()) != ownLink {
			watch.misses = 0

			return true
		}

		answered := lanAnswers(gateway)
		if answered && dev == stationPort {
			watch.finished = true
		}

		if answered || dev != stationPort || watch.finished || Flashing() {
			watch.misses = 0

			return answered
		}

		rx, _ := rxPackets("/sys/class/net", stationPort)

		arp, _ := os.ReadFile("/proc/net/arp")
		if watch.rejoin(gateway, rx, string(arp)) {
			log.Warn("BCO receives Wi-Fi frames but gateway ARP stays unanswered, rejoining once")

			err := rejoinStation(filepath.Join(wpactrl.Dir, stationPort))
			if err != nil {
				log.Warn("BCO Wi-Fi rejoin failed", "err", err)
			}
		}

		return false
	}
}

func (w *gatewayWatch) rejoin(gateway string, rx uint64, arp string) bool {
	grew := rx > w.lastRX
	w.lastRX = rx

	if w.gateway != gateway {
		w.gateway, w.misses = gateway, 0
	}

	missing, reachable := gatewayARP(gateway, arp)
	w.finished = w.finished || reachable

	if w.finished || !grew || !missing {
		w.misses = 0

		return false
	}

	w.misses++
	w.finished = w.misses >= lanRadioMiss

	return w.finished
}

// Require a positive incomplete entry, not simply a missing one. Be conservative
// when another LAN neighbour is known: local playback could still be working.
func gatewayARP(gateway, arp string) (bool, bool) {
	const fields = 6

	missing := false

	for line := range strings.SplitSeq(arp, "\n") {
		columns := strings.Fields(line)
		if len(columns) != fields || columns[5] != stationPort {
			continue
		}

		if columns[2] != "0x0" {
			return false, true
		}

		if columns[0] == gateway {
			missing = true
		}
	}

	return missing, false
}

// DISCONNECT reaches the BCO as FORGET. Give the AP time to process the
// departure. Always request reconnection, even if the first reply was lost.
// The Wi-Fi manager renews the lease on CTRL-EVENT-CONNECTED.
func rejoinStation(path string) error {
	conn, err := wpactrl.Dial(path)
	if err != nil {
		return fmt.Errorf("open station control: %w", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
	defer cancel()

	status, err := conn.Status(ctx)
	if err != nil {
		return fmt.Errorf("station status: %w", err)
	}

	if status["wpa_state"] != "COMPLETED" || status["ip_address"] == "" {
		return nil
	}

	left := conn.OK(ctx, "DISCONNECT")

	time.Sleep(time.Second)

	rejoin, stop := context.WithTimeout(context.Background(), pingTimeout)
	defer stop()

	err = conn.OK(rejoin, "RECONNECT")
	if err != nil {
		return fmt.Errorf("reconnect: %w", err)
	}

	if left != nil {
		return fmt.Errorf("disconnect: %w", left)
	}

	return nil
}
