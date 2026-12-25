// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package outputs

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/raop"
	"github.com/stein155/soundtap/app/internal/safego"
)

// blockDuration is one block of the mix: 20 ms.
const blockDuration = time.Duration(audio.BlockBytes) * time.Second / time.Duration(audio.BytesPerSecond)

// An output sounds a block when the leader does, plus its own delay: the leader's sound
// delay (Deps.SoundDelay) after the Mixer handed it over. A receiver wants a block about
// raop.Latency before it sounds, so the block is held for the rest in whole blocks, and
// the remainder is the lead its session is told.
const (
	// ringBlocks is the mix kept for the delay line: 2.56 s, more than the leader's delay
	// and the longest delay of an output together.
	ringBlocks = 128
	maxHold    = ringBlocks - 8
	// The lead may wander this far below and above raop.Latency before the hold moves. A
	// move repeats or skips sound, so the leader's delay settling by a block must not
	// cause one.
	leadUnder = 50 * time.Millisecond
	leadOver  = 150 * time.Millisecond
	// minLead is the shortest lead a receiver is asked to keep up with. A leader that
	// sounds sooner than this has the output play late.
	minLead = 250 * time.Millisecond
)

const (
	// stallAfter without a block, the mix has stopped: standby, or the speaker follows.
	stallAfter = 3 * time.Second
	// silenceAfter of digital silence, an output is left free for whatever else wants it.
	// A pause between two tracks is shorter.
	silenceAfter = 2 * time.Minute
	// retryAfter is the pause before an output that did not answer is tried again.
	retryAfter     = 10 * time.Second
	busyRetryAfter = 30 * time.Second
	dialTimeout    = 15 * time.Second
	lookEvery      = time.Second
)

// ring is the newest blocks of the mix. The Mixer writes it and must never wait: its lock
// is held for one copy only.
type ring struct {
	mu     sync.Mutex
	blocks [ringBlocks][audio.BlockBytes]byte
	head   uint64    // blocks written so far
	last   time.Time // the newest block
	sound  time.Time // the newest block that was not digital silence
}

// put adds one block, which had sound at the time given or none at the zero time.
func (r *ring) put(block []byte, now, sound time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	copy(r.blocks[r.head%ringBlocks][:], block)
	r.head++
	r.last = now

	if !sound.IsZero() {
		r.sound = sound
	}
}

// read copies block index into dst, and reports false when it is gone.
func (r *ring) read(index uint64, dst *[audio.BlockBytes]byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if index >= r.head || r.head-index > ringBlocks {
		return false
	}

	*dst = r.blocks[index%ringBlocks]

	return true
}

// flow is how many blocks came in, and whether the mix runs and has sound.
func (r *ring) flow(now time.Time) (uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.head, now.Sub(r.last) < stallAfter && now.Sub(r.sound) < silenceAfter
}

// TapMix takes each block of the mix as the Mixer hands it to this speaker's own output
// (audio.MixTapper). It never waits.
func (h *Hub) TapMix(pcm []byte) {
	if !h.live.Load() {
		return
	}

	now := h.deps.Now()

	for ; len(pcm) >= audio.BlockBytes; pcm = pcm[audio.BlockBytes:] {
		block, sound := pcm[:audio.BlockBytes], now
		if audio.AllZero(block) {
			sound = time.Time{}
		}

		h.ring.put(block, now, sound)
	}

	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Run feeds the outputs and looks after their sessions until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	ticker := time.NewTicker(lookEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			h.closeAll()

			return
		case <-h.wake:
			h.pump()
		case <-h.poke:
			h.keep(ctx)
		case <-ticker.C:
			h.keep(ctx)
		}
	}
}

// closeAll says goodbye to every receiver before soundtapd goes: one that is not told
// keeps itself for this speaker, and answers busy when soundtapd comes back.
func (h *Hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()

	for _, dev := range h.devices {
		if dev.session != nil {
			dev.session.Close()
		}
	}
}

// pump gives every session the blocks that are due.
func (h *Hub) pump() {
	h.mu.Lock()
	defer h.mu.Unlock()

	head, _ := h.ring.flow(h.deps.Now())
	sound := h.deps.SoundDelay()

	for _, dev := range h.devices {
		if dev.session != nil {
			h.feed(dev, head, sound)
		}
	}
}

// holdFor is how many blocks an output that sounds total after the Mixer is held back,
// given the hold it has: unchanged while the lead that leaves stays near raop.Latency.
func holdFor(total time.Duration, have int) int {
	lead := total - time.Duration(have)*blockDuration
	if lead >= raop.Latency-leadUnder && lead < raop.Latency+leadOver {
		return have
	}

	return int(min(max(total-raop.Latency, 0)/blockDuration, maxHold))
}

// feed writes dev's session the blocks up to its place in the delay line. The caller
// holds mu.
func (h *Hub) feed(dev *device, head uint64, sound time.Duration) {
	total := sound + time.Duration(dev.DelayMS)*time.Millisecond

	hold := holdFor(total, dev.hold)
	if !dev.fed || hold != dev.hold {
		// A longer hold plays the last blocks again, a shorter one skips some: that is
		// the delay moving.
		dev.hold, dev.fed = hold, true
		dev.next = head - min(head, uint64(hold)) //nolint:gosec // G115: hold is 0..maxHold
	}

	lead := max(total-time.Duration(dev.hold)*blockDuration, minLead)

	for ; dev.next+uint64(dev.hold) < head; dev.next++ { //nolint:gosec // G115: hold is 0..maxHold
		// A block that is gone was overwritten while this goroutine was kept waiting.
		if h.ring.read(dev.next, &h.scratch) {
			dev.session.Write(dev.resampler.Convert(h.scratch[:]), lead)
		}
	}
}

// keep is the look once a second and after every change: sessions are opened and closed,
// the file is written, and whoever taps the mix hears whether it is still wanted.
func (h *Hub) keep(ctx context.Context) {
	// Asked without the lock, and only while an output is on: it reads a file.
	held := h.anyOn() && h.deps.Hold()
	now := h.deps.Now()

	h.mu.Lock()
	h.held = held
	_, flowing := h.ring.flow(now)
	flowing = flowing && !held

	for _, dev := range h.devices {
		h.step(ctx, dev, flowing, now)
	}

	active := h.activeLocked()
	h.live.Store(active)
	changed := active != h.active
	h.active = active
	dirty, scan := h.dirty, h.scanDue(now)
	h.mu.Unlock()

	if dirty {
		h.save()
	}

	if changed && h.deps.Changed != nil {
		h.deps.Changed()
	}

	if scan {
		safego.Go("outputs.scan", func() { h.scan(ctx) })
	}
}

// anyOn reports whether an output is switched on.
func (h *Hub) anyOn() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.countOn() > 0
}

// step moves one output along: a session that ended, one that is no longer wanted, or one
// that is due. The caller holds mu.
func (h *Hub) step(ctx context.Context, dev *device, flowing bool, now time.Time) {
	switch {
	case dev.session != nil && ended(dev.session):
		// The receiver hung up. It is not taken back: whoever took it meant to.
		release(dev)
		dev.On, dev.state, h.dirty = false, StateLost, true
		h.deps.Log.Info("output lost", "id", dev.ID)
	case dev.session != nil && !flowing:
		release(dev)
		dev.state = StateIdle
	case dev.session != nil || !dev.On || dev.dialing:
	case !dev.Addr.IsValid():
		dev.state = StateUnreachable
	case flowing && !now.Before(dev.retry):
		dev.dialing, dev.state = true, StateConnecting
		id, level := dev.ID, dev.level()
		receiver := raop.Receiver{Addr: dev.Addr, AuthSetup: dev.AuthSetup}

		safego.Go("outputs.dial", func() { h.dial(ctx, id, receiver, level) })
	case !flowing && dev.state != StateUnreachable && dev.state != StateBusy:
		dev.state = StateIdle
	default:
	}
}

// ended reports whether session is over.
func ended(session Session) bool {
	select {
	case <-session.Done():
		return true
	default:
		return false
	}
}

// release ends dev's session, if it has one. The caller holds the hub's mu.
func release(dev *device) {
	if dev.session == nil {
		return
	}

	// Closing says goodbye to the receiver, which may take as long as a call does.
	safego.Go("outputs.close", dev.session.Close)

	dev.session, dev.resampler, dev.fed = nil, nil, false
}

// dial opens a session with receiver for output id and sets its volume before any sound.
func (h *Hub) dial(ctx context.Context, output string, receiver raop.Receiver, level int) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	session, err := h.deps.Dial(ctx, receiver)
	if err == nil {
		err = session.SetVolume(ctx, level)
		if err != nil {
			session.Close()
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	dev := h.devices[output]
	if dev != nil {
		dev.dialing = false
	}

	switch {
	case dev == nil || !dev.On || dev.session != nil:
		// Switched off, forgotten or served by another dial meanwhile.
		if err == nil {
			safego.Go("outputs.close", session.Close)
		}
	case err == nil:
		dev.session, dev.resampler, dev.state = session, audio.NewResampler(raop.SampleRate), StatePlaying
		if now := dev.level(); now != level {
			// The volume moved while the session opened.
			safego.Go("outputs.volume", func() { _ = session.SetVolume(context.WithoutCancel(ctx), now) })
		}

		h.deps.Log.Info("output plays along", "id", output)
	case errors.Is(err, raop.ErrRefused):
		dev.On, dev.state, h.dirty = false, StateRefused, true
		h.deps.Log.Info("output refuses", "id", output, "err", err)
	case errors.Is(err, raop.ErrBusy):
		// Tried again: it is free once the other sender stops, and after a soundtapd that
		// died it is this speaker's own last session the receiver still holds.
		dev.state, dev.retry = StateBusy, h.deps.Now().Add(busyRetryAfter)
		h.deps.Log.Info("output is busy", "id", output)
	default:
		dev.state, dev.retry = StateUnreachable, h.deps.Now().Add(retryAfter)
		h.deps.Log.Info("output does not answer", "id", output, "err", err)
	}

	h.look()
}
