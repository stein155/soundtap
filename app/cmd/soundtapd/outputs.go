// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/btout"
	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/outputs"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

// mixOutputs is where tapWriter.TapMix passes the mix on to: the outputs of another kind
// (AirPlay speakers of other makers, Cast devices and Bluetooth speakers, ADRs 0152 to
// 0154). Nil until startOutputs.
//
//nolint:gochecknoglobals // process-wide: the pump builds a new tapWriter at every sink open
var mixOutputs atomic.Pointer[outputs.Hub]

// playsAlong is whether another device plays along with this speaker: a Snapcast listener
// or an output of another kind. Either has the speaker's own sound delayed; only a listener
// has snapserver fed (audioTap.SetMultiroom).
type playsAlong struct {
	listening atomic.Bool
	outputs   func() bool
	set       func(lead, listeners bool)
	// hold keeps a listener that is gone counted for this long after it was last seen
	// (listenerHold); zero counts it gone at once.
	hold time.Duration
	// now is the clock of hold; nil is time.Now.
	now func() time.Time
	// heard is when a listener was last seen, under mu.
	heard time.Time
	// mu makes each look and its switch one step: the watch and the outputs call apply
	// at any time, and a stale look must not switch the tap off after a fresh one.
	mu sync.Mutex
}

// listenerHold is how long the tap into snapserver and the leader's delay stay on after the
// last listener is gone. A follower whose stream falls too far behind on Wi-Fi reconnects
// about a second later; a watch tick that fell in that second switched both off, and the
// reconnected follower got no stream until a later tick switched them on again, while the
// leader skipped and then repeated its delay (C3, 2 January 2027). The hold spans the
// reconnect and a watch tick or two; a follower that left for good costs 10 s of a tap
// that nobody reads.
const listenerHold = 10 * time.Second

// listener takes what the multiroom watch says about Snapcast listeners.
func (p *playsAlong) listener(listening bool) {
	p.mu.Lock()

	now := time.Now
	if p.now != nil {
		now = p.now
	}

	switch at := now(); {
	case listening:
		p.heard = at
	case !p.heard.IsZero() && at.Sub(p.heard) < p.hold:
		listening = true
	default: // gone, and longer ago than hold
	}

	// Under mu: a look that lost the race must not store its answer after a fresher one.
	p.listening.Store(listening)
	p.mu.Unlock()
	p.apply()
}

// left ends hold at once: a listener the owner took out or forgot, or a follower that left
// by itself (standby included), is gone for good, and the next watch tick switches off what
// nobody hears instead of keeping the leader delayed for hold.
func (p *playsAlong) left() {
	p.mu.Lock()
	p.heard = time.Time{}
	p.mu.Unlock()
}

// apply switches the delay for both kinds together, and the tap for listeners.
func (p *playsAlong) apply() {
	p.mu.Lock()
	defer p.mu.Unlock()

	listening := p.listening.Load()
	p.set(listening || p.outputs(), listening)
}

// startOutputs starts the outputs of another kind off this speaker's mix and hands them to
// the web server, whose multiroom list shows them.
func startOutputs(ctx context.Context, wiring *audioWiring, tap *audioTap) *playsAlong {
	spot := wiring.spot
	along := &playsAlong{outputs: func() bool { return false }, hold: listenerHold, set: func(lead, listeners bool) {
		tap.SetMultiroom(lead, listeners)
		// Spotify's downloads are held while followers listen (the group stream shares the
		// Wi-Fi), on every look and not only at a change: a librespot that restarted starts
		// with the cap off. Off the loop, which a slow librespot must not hold up.
		goSafe("download-cap", func() { _ = spot.SetDownloadCap(ctx, listeners) })
	}}
	webSrv := wiring.web

	deps := outputs.Deps{
		Path: filepath.Join(wiring.home, "outputs.json"),
		// In 1.0 the app does not show outputs (OUTPUTS_SHOWN in the Group page): only the
		// API switches one on. One left on from before would play along with no switch in
		// sight, so each start has them all off until the API says otherwise.
		OffAtStart: true,
		SoundDelay: tap.SoundDelay,
		// A follower plays its leader's mix, a delay behind: its outputs rest. So do they
		// while an alarm rings here: it wakes its own room only (ADR 0147).
		Hold: func() bool {
			host, _ := webSrv.Follow()

			return host != "" || webSrv.AlarmSounds(ctx)
		},
		Changed: along.apply,
		Scan: func(ctx context.Context, serviceType string) ([]mdns.Instance, error) {
			return mdns.Scan(ctx, sysbus.Address, serviceType)
		},
		Ours:     webSrv.SpeakerAt,
		Dial:     nil,
		DialCast: nil,
		// The Bluetooth side, set below on a speaker that can send to Bluetooth devices.
		DialBluetooth: nil, PairBluetooth: nil, ScanBluetooth: nil, ForgetBluetooth: nil,
		PhonePlays: nil, KeptBluetooth: nil,
		Now: nil,
		Log: wiring.log.With("comp", "outputs"),
	}
	if wiring.bt != nil {
		bluetoothOutputs(&deps, wiring)
	}

	hub := outputs.New(deps)
	along.outputs = hub.Active

	// The file follows outputs.json from the start: one a factory reset or an older
	// build left behind is put right before bt.sh reads it again.
	if deps.KeptBluetooth != nil {
		deps.KeptBluetooth(hub.BluetoothAddrs())
	}

	mixOutputs.Store(hub)
	webSrv.SetOutputs(hub)
	goSafe("outputs", func() { hub.Run(ctx) })

	return along
}

// btOutputsFile names the kept Bluetooth outputs, one address a line, for bt.sh and
// bt-ctl.sh (ADR 0154): bt.sh starts bluealsa's source role while it names any, and the
// phone code in both leaves those devices alone. In soundtapd's home on nv.
const btOutputsFile = "bt-outputs"

// btOutputsMode lets bt-ctl.sh read the file; addresses of the owner's own devices are no
// secret on the speaker.
const btOutputsMode = 0o644

// bluetoothOutputs lets the outputs play to Bluetooth speakers, on a speaker whose
// Bluetooth agent runs: a model with the radio, on its firmware.
func bluetoothOutputs(deps *outputs.Deps, wiring *audioWiring) {
	stack := &btout.Stack{Bus: bluetoothBus, Expect: wiring.bt.Expect}
	speaker, path, log := wiring.sp, filepath.Join(wiring.home, btOutputsFile), deps.Log

	deps.DialBluetooth = func(ctx context.Context, addr string) (outputs.Session, error) {
		session, err := stack.Dial(ctx, addr)
		if err != nil {
			return nil, err //nolint:wrapcheck // btout's errors are what dial tells apart
		}

		return session, nil
	}
	deps.PairBluetooth = stack.Pair
	deps.ScanBluetooth = stack.Scan
	deps.ForgetBluetooth = stack.Forget
	deps.PhonePlays = func() bool { return speaker.StatusSnapshot().Source == sourceBluetooth }
	deps.KeptBluetooth = func(addrs []string) { keepBTOutputs(path, addrs, log) }
}

// keepBTOutputs writes addrs to the file at path, or removes it when there are none, and
// wakes bt.sh when that changed what it holds.
func keepBTOutputs(path string, addrs []string, log *slog.Logger) {
	want := ""
	if len(addrs) > 0 {
		want = strings.Join(addrs, "\n") + "\n"
	}

	have, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Warn("bluetooth outputs file", "err", err)
	}

	if string(have) == want {
		return
	}

	if want == "" {
		err = atomicjson.Remove(path)
	} else {
		err = atomicjson.WriteFile(path, []byte(want), btOutputsMode)
	}

	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Warn("bluetooth outputs file not written", "err", err)

		return
	}

	wakeBluetooth(btWakeFIFO)
}

// btOutputAt reports whether BlueZ's device object is a kept Bluetooth output: the agent's
// Hooks.Output, which the hub answers once it has started.
func btOutputAt(device dbus.ObjectPath) bool {
	return btOutputAddr(btout.Address(device))
}

// btOutputAddr reports whether a paired device's address is a kept Bluetooth output's. Before
// the hub starts, the agent already runs: the file the hub wrote last answers until then, so
// an output that connects back at boot is not taken for a phone.
func btOutputAddr(addr string) bool {
	if hub := mixOutputs.Load(); hub != nil {
		return hub.IsBluetooth(addr)
	}

	path := btOutputsPath.Load()
	if path == nil {
		return false
	}

	kept, err := os.ReadFile(*path)
	if err != nil {
		return false // none kept
	}

	return slices.ContainsFunc(strings.Fields(string(kept)), func(line string) bool {
		return strings.EqualFold(line, addr)
	})
}

// btOutputsPath is where btOutputsFile is, once soundtapd knows its home.
//
//nolint:gochecknoglobals // process-wide, as mixOutputs: the agent's hook reads it
var btOutputsPath atomic.Pointer[string]
