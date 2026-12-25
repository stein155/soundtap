// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/outputs"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

// mixOutputs is where tapWriter.TapMix passes the mix on to: the outputs of another kind
// (AirPlay speakers of other makers and Cast devices, ADRs 0152 and 0153). Nil until
// startOutputs.
//
//nolint:gochecknoglobals // process-wide: the pump builds a new tapWriter at every sink open
var mixOutputs atomic.Pointer[outputs.Hub]

// playsAlong is whether another device plays along with this speaker: a Snapcast listener
// or an output of another kind. Either has the mix tapped and the speaker's own sound
// delayed (audioTap.SetMultiroom).
type playsAlong struct {
	listening atomic.Bool
	outputs   func() bool
	set       func(bool)
	// mu makes each look and its switch one step: the watch and the outputs call apply
	// at any time, and a stale look must not switch the tap off after a fresh one.
	mu sync.Mutex
}

// listener takes what the multiroom watch says about Snapcast listeners.
func (p *playsAlong) listener(listening bool) {
	p.listening.Store(listening)
	p.apply()
}

// apply switches the tap and the delay for both kinds together.
func (p *playsAlong) apply() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.set(p.listening.Load() || p.outputs())
}

// startOutputs starts the outputs of another kind off this speaker's mix and hands them to
// the web server, whose multiroom list shows them.
func startOutputs(ctx context.Context, wiring *audioWiring, tap *audioTap) *playsAlong {
	along := &playsAlong{outputs: func() bool { return false }, set: tap.SetMultiroom}
	webSrv := wiring.web

	hub := outputs.New(outputs.Deps{
		Path:       filepath.Join(wiring.home, "outputs.json"),
		SoundDelay: tap.SoundDelay,
		// A follower plays its leader's mix, a delay behind: its outputs rest.
		Hold: func() bool {
			host, _ := webSrv.Follow()

			return host != ""
		},
		Changed: along.apply,
		Scan: func(ctx context.Context, serviceType string) ([]mdns.Instance, error) {
			return mdns.Scan(ctx, sysbus.Address, serviceType)
		},
		Ours:     webSrv.SpeakerAt,
		Dial:     nil,
		DialCast: nil,
		Now:      nil,
		Log:      wiring.log.With("comp", "outputs"),
	})
	along.outputs = hub.Active

	mixOutputs.Store(hub)
	webSrv.SetOutputs(hub)
	goSafe("outputs", func() { hub.Run(ctx) })

	return along
}
