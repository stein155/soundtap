// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package outputs

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/btout"
	"github.com/stein155/soundtap/app/internal/cast"
	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/raop"
	"github.com/stein155/soundtap/app/internal/safego"
)

// blockDuration is one block of the mix: 20 ms.
const blockDuration = time.Duration(audio.BlockBytes) * time.Second / time.Duration(audio.BytesPerSecond)

// An output sounds a block when the leader does, plus its own delay: the leader's sound
// delay (Deps.SoundDelay) after the Mixer handed it over. An AirPlay receiver wants a block
// about raop.Latency before it sounds, so the block is held for the rest in whole blocks,
// and the remainder is the lead its session is told. A Cast device sounds a block when it
// has played what it keeps before it, as long as it likes (cast.Session.Buffered): it is
// held for what that leaves, which is nothing when the device keeps more than the leader's
// delay, and then it plays late. A Bluetooth device is held as a Cast device is, for what its
// own buffer leaves (btout.Session.Buffered), which is little enough that it always fits.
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
	// castGuess is what a Cast device is taken to keep until it says: the least seen.
	castGuess = 2 * time.Second
	// castLateAfter is how much later than the group a Cast device may play before its row
	// says so.
	castLateAfter = 300 * time.Millisecond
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
	// retryMost bounds the pause, which doubles at each call in a row that fails: an output
	// left switched on that stays away (a TV asleep, headphones in a drawer) is not called
	// every few seconds for as long as the speaker plays.
	retryMost = 2 * time.Minute
	// maxDoublings keeps the doubling's shift far from overflow; retryMost is reached first.
	maxDoublings = 8
	dialTimeout  = 15 * time.Second
	// btDialTimeout covers pairing, bt.sh restarting the stack with the source role, and
	// the connection: a minute at most.
	btDialTimeout = time.Minute
	lookEvery     = time.Second
	// checkAfter without a search, an output is not called before one: a router that
	// restarted may have handed its address to another device meanwhile (scan).
	checkAfter = 5 * time.Minute
)

// ring is the newest blocks of the mix. The Mixer writes it and must never wait: its lock
// is held for one copy only.
type ring struct {
	mu     sync.Mutex
	blocks [ringBlocks][audio.BlockBytes]byte
	head   uint64    // blocks written so far
	start  uint64    // the first block since the mix became wanted again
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

	if index < r.start || index >= r.head || r.head-index > ringBlocks {
		return false
	}

	*dst = r.blocks[index%ringBlocks]

	return true
}

// restart forgets what the ring holds: it is from before the mix was last wanted.
func (r *ring) restart() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.start, r.last, r.sound = r.head, time.Time{}, time.Time{}
}

// flow is how many blocks came in, the first one that may play, and whether the mix runs
// and has sound.
func (r *ring) flow(now time.Time) (uint64, uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.head, r.start, now.Sub(r.last) < stallAfter && now.Sub(r.sound) < silenceAfter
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

// TakesMix reports whether TapMix keeps the blocks it is given: an output is on, also one
// that is being called again. It never waits.
func (h *Hub) TakesMix() bool { return h.live.Load() }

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

	sessions := make([]Session, 0, len(h.devices))

	for _, dev := range h.devices {
		if dev.session != nil {
			sessions = append(sessions, dev.session)
			dev.session, dev.resampler, dev.fed = nil, nil, false
		}
	}

	h.mu.Unlock()

	// Together and without the lock: each goodbye may take as long as a call does.
	var wait sync.WaitGroup
	for _, session := range sessions {
		wait.Go(session.Close)
	}

	wait.Wait()
}

// pump gives every session the blocks that are due.
func (h *Hub) pump() {
	h.mu.Lock()
	defer h.mu.Unlock()

	head, start, _ := h.ring.flow(h.deps.Now())
	sound := h.deps.SoundDelay()

	for _, dev := range h.devices {
		if dev.session != nil {
			h.feed(dev, head, start, sound)
		}
	}
}

// holdFor is how many blocks an output that sounds total after the Mixer is held back,
// given the hold it has and the time it keeps a block before it sounds it: unchanged while
// the lead that leaves stays near that time.
func holdFor(total time.Duration, have int, latency time.Duration) int {
	lead := total - time.Duration(have)*blockDuration
	if lead >= latency-leadUnder && lead < latency+leadOver {
		return have
	}

	return int(min(max(total-latency, 0)/blockDuration, maxHold))
}

// buffered is a session that says how long its device keeps a block (cast.Session).
type buffered interface {
	Buffered() (time.Duration, bool)
}

// latency is how long dev keeps a block before it sounds it, and whether that is known
// and not a guess. The caller holds mu.
func (dev *device) latency() (time.Duration, bool) {
	if dev.Kind == multiroom.KindAirPlay {
		if session, ok := dev.session.(interface{ Latency() time.Duration }); ok {
			return session.Latency(), true // longer for an AirPlay 2 receiver timed by NTP
		}

		return raop.Latency, true
	}

	if session, ok := dev.session.(buffered); ok {
		if keeps, known := session.Buffered(); known {
			return keeps, true
		}
	}

	if dev.Kind == multiroom.KindBluetooth {
		return btout.Latency, false
	}

	return castGuess, false
}

// castState is what a Cast session's row says: playing while it sounds with the group,
// late while its buffer has it play later or nobody knows yet. The caller holds mu.
func (dev *device) castState(sound time.Duration) string {
	keeps, known := dev.latency()
	total := sound + time.Duration(dev.DelayMS)*time.Millisecond

	if known && keeps+time.Duration(dev.hold)*blockDuration-total < castLateAfter {
		return StatePlaying
	}

	return StateLate
}

// feed writes dev's session the blocks up to its place in the delay line, never one from
// before start. The caller holds mu.
func (h *Hub) feed(dev *device, head, start uint64, sound time.Duration) {
	total := sound + time.Duration(dev.DelayMS)*time.Millisecond

	latency, _ := dev.latency()

	hold := holdFor(total, dev.hold, latency)
	if !dev.fed || hold != dev.hold {
		// A longer hold plays the last blocks again, a shorter one skips some: that is
		// the delay moving.
		dev.hold, dev.fed = hold, true
		// Until the line has filled from start, nothing is due.
		dev.next = max(head-min(head, uint64(hold)), start) //nolint:gosec // G115: hold is 0..maxHold
	}

	lead := max(total-time.Duration(dev.hold)*blockDuration, minLead)

	for ; dev.next+uint64(dev.hold) < head; dev.next++ { //nolint:gosec // G115: hold is 0..maxHold
		// A block that is gone was overwritten while this goroutine was kept waiting.
		if !h.ring.read(dev.next, &h.scratch) {
			continue
		}

		if dev.resampler != nil {
			dev.session.Write(dev.resampler.Convert(h.scratch[:]), lead)
		} else {
			dev.session.Write(h.scratch[:], lead)
		}
	}
}

// keep is the look once a second and after every change: sessions are opened and closed,
// the file is written, and whoever taps the mix hears whether it is still wanted.
func (h *Hub) keep(ctx context.Context) {
	// Asked without the lock, and only while an output is on: it reads a file.
	on, bluetooth := h.anyOn()
	held := on && h.deps.Hold()
	phone := bluetooth && h.deps.PhonePlays != nil && h.deps.PhonePlays()
	now := h.deps.Now()

	h.mu.Lock()
	h.held, h.phone = held, phone
	_, _, flowing := h.ring.flow(now)
	flowing = flowing && !held
	sound := h.deps.SoundDelay()

	if !now.Before(h.btFoundUntil) {
		clear(h.btFound)
	}

	for id, dev := range h.devices {
		if h.atSpeaker(id, dev) {
			continue
		}

		h.step(ctx, dev, flowing, now)
		h.followMute(dev)

		if dev.session != nil && dev.Kind == multiroom.KindCast {
			dev.state = dev.castState(sound)
		}
	}

	h.refreshLive()
	active := h.timedLocked()
	changed := active != h.active
	h.active = active
	dirty, scan := h.dirty, h.scanDue(now, flowing)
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

// atSpeaker stops an output that is on from playing on a SoundTap speaker, and reports
// whether it did. One that turns out to be a speaker, kept by an older version or found
// before discovery knew of it, is forgotten, list open or not. One whose address a speaker
// took after a new lease, this one included, is kept: the mix would play through that
// speaker's own receiver, so it is called nowhere until a search finds where it went
// (moved). The caller holds mu.
func (h *Hub) atSpeaker(output string, dev *device) bool {
	switch {
	case !dev.On:
		return false
	case h.named(&dev.Device):
		h.forgetSpeaker(output)
	case h.ours(&dev.Device) && (dev.session == nil || !ended(dev.session)):
		// A session that ended is step's: a hang-up switches the output off.
		if dev.state != StateUnreachable {
			h.deps.Log.Info("a speaker is at an output's address", "id", output)
		}

		release(dev)

		dev.state = StateUnreachable
	default:
		return false
	}

	return true
}

// anyOn reports whether an output is switched on, and whether a Bluetooth one is.
func (h *Hub) anyOn() (bool, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.countOn() > 0, h.bluetoothOn()
}

// step moves one output along: a session that ended, one that is no longer wanted, or one
// that is due. The caller holds mu.
func (h *Hub) step(ctx context.Context, dev *device, flowing bool, now time.Time) {
	if dev.session != nil && ended(dev.session) {
		h.sessionEnded(dev, now)

		return
	}

	switch {
	case dev.Kind == multiroom.KindBluetooth && h.phone && dev.On && !dev.unpaired:
		// One role at a time (ADR 0154): the phone's link plays, the output's rests. One not
		// yet paired is paired first (due), before BlueZ forgets the device it found.
		release(dev)
		dev.state = StatePhone
	case dev.session != nil && !flowing:
		release(dev)
		dev.state = StateIdle
	case dev.session != nil || !dev.On || dev.dialing:
	case h.waits(dev, flowing, now):
	default:
		h.due(ctx, dev, flowing, now)
	}
}

// due moves along an output that is on and has no session nor a call going: it is paired or
// called when its time has come. The caller holds mu.
func (h *Hub) due(ctx context.Context, dev *device, flowing bool, now time.Time) {
	switch {
	case dev.Kind != multiroom.KindBluetooth && !dev.Addr.IsValid():
		dev.state, dev.away = StateUnreachable, true
	case dev.unpaired && h.deps.PairBluetooth != nil:
		// Paired now, not when the music starts: BlueZ forgets a found device 30 s
		// after the search.
		if !now.Before(dev.retry) {
			dev.dialing, dev.state = true, StateConnecting
			output := dev.ID

			safego.Go("outputs.btpair", func() { h.pairBluetooth(ctx, output) })
		}
	case flowing && !now.Before(dev.retry):
		dev.dialing, dev.state = true, StateConnecting

		output, level := dev.ID, dev.level()
		dev.dialMuted = dev.Muted

		if dev.followed {
			level = dev.Percent // the device's own mute stands, whichever it is now
		}

		open := h.opener(&dev.Device, level)

		timeout := dialTimeout
		if dev.Kind == multiroom.KindBluetooth {
			timeout = btDialTimeout
		}

		safego.Go("outputs.dial", func() { h.dial(ctx, output, open, level, timeout) })
	case !flowing && dev.state != StateUnreachable && dev.state != StateBusy:
		dev.state = StateIdle
	default:
	}
}

// waits holds back an AirPlay or Cast output that is on and has no session nor a call
// going, and reports whether it did. One whose address another device has (taken) is called
// nowhere: it says unreachable, which keeps the searches going, until one finds where it
// went (moved) or it is back. One about to be called after no search ran for checkAfter
// waits for one, which says whether it is still where it was; one that does not answer has
// searches of its own. Bluetooth has an address of its own. The caller holds mu.
func (h *Hub) waits(dev *device, flowing bool, now time.Time) bool {
	switch {
	case h.taken(dev.ID, dev):
		h.stopTaken(dev.ID, dev)
	case flowing && !now.Before(dev.retry) && dev.Kind != multiroom.KindBluetooth &&
		dev.state != StateUnreachable && h.deps.Scan != nil && now.Sub(h.scanned) >= checkAfter:
		dev.state, h.check = StateConnecting, true
	default:
		return false
	}

	return true
}

// stopTaken stops output dev, whose address another device has (taken). The caller holds
// mu.
func (h *Hub) stopTaken(output string, dev *device) {
	if dev.state != StateUnreachable {
		h.deps.Log.Info("another device is at an output's address", "id", output)
	}

	release(dev)

	dev.state = StateUnreachable
}

// occupied reports whether a speaker (atSpeaker) or another device (taken) turned out to be
// at output dev's address. The caller holds mu.
func (h *Hub) occupied(output string, dev *device) bool {
	return h.ours(&dev.Device) || h.taken(output, dev)
}

// sessionEnded takes in a session that is over. The caller holds mu.
func (h *Hub) sessionEnded(dev *device, now time.Time) {
	hungUp, why := dev.session.HungUp(), dev.session.Err()
	release(dev)

	if hungUp {
		// The receiver hung up. It is not taken back: whoever took it meant to.
		dev.On, dev.state, h.dirty = false, StateLost, true
		h.deps.Log.Info("output lost", "id", dev.ID, "err", why)

		return
	}
	// The network failed it, this speaker's or the receiver's: tried again.
	dev.state, dev.retry = StateUnreachable, now.Add(dev.backoff(dev.retryAfter()))
	h.deps.Log.Info("output dropped", "id", dev.ID, "err", why)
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

// retryAfter is the pause before dev is called again after it did not answer. Calling a
// Bluetooth device that is not there pages for seconds on the radio the Wi-Fi shares.
func (dev *device) retryAfter() time.Duration {
	if dev.Kind == multiroom.KindBluetooth {
		return busyRetryAfter
	}

	return retryAfter
}

// backoff counts one more call in a row that failed and returns the pause before the next:
// base, doubled for each failure before it, up to retryMost.
func (dev *device) backoff(base time.Duration) time.Duration {
	dev.misses++
	dev.away = true

	return min(base<<min(dev.misses-1, maxDoublings), retryMost)
}

// start takes in session, open now. The caller holds the hub's mu.
func (dev *device) start(session Session) {
	// A Bluetooth dial pairs the device as it connects, so a session means paired, also when a
	// search found it not paired while the dial ran (scanBluetooth): else it would not rest
	// for a phone.
	dev.session, dev.state, dev.misses, dev.away, dev.unpaired = session, StatePlaying, 0, false, false

	switch dev.Kind {
	case multiroom.KindCast:
		dev.state = StateLate // until the device says how much it keeps
	case multiroom.KindAirPlay:
		dev.resampler = audio.NewResampler(raop.SampleRate)
	default: // a Bluetooth session converts for itself, to the rate bluealsa chose
	}
}

// opener is how a session with dev is opened, by its kind, at level of its volume.
func (h *Hub) opener(dev *Device, level int) func(ctx context.Context) (Session, error) {
	if dev.Kind == multiroom.KindBluetooth {
		addr := btAddr(dev.ID)

		return func(ctx context.Context) (Session, error) { return h.deps.DialBluetooth(ctx, addr) }
	}

	if dev.Kind == multiroom.KindCast {
		// A Cast device plays as soon as it loads the stream: it gets the volume before.
		addr := dev.Addr

		return func(ctx context.Context) (Session, error) { return h.deps.DialCast(ctx, addr, level) }
	}

	receiver := raop.Receiver{Addr: dev.Addr, AuthSetup: dev.AuthSetup, AirPlay2: dev.AirPlay2, Volume: level}

	return func(ctx context.Context) (Session, error) { return h.deps.Dial(ctx, receiver) }
}

// pairBluetooth pairs with the Bluetooth output id, found and switched on.
func (h *Hub) pairBluetooth(ctx context.Context, output string) {
	ctx, cancel := context.WithTimeout(ctx, btDialTimeout)
	defer cancel()

	err := h.deps.PairBluetooth(ctx, btAddr(output))

	h.mu.Lock()
	defer h.mu.Unlock()

	dev := h.devices[output]
	if dev == nil {
		// Forgotten while it paired: the pairing goes too, or it would be taken for a phone.
		h.forgetPairing(output) //nolint:contextcheck // the unpairing outlives this pairing

		return
	}

	dev.dialing = false

	switch {
	case err == nil:
		dev.unpaired, dev.misses = false, 0

		if dev.On {
			dev.state = StateIdle
		}

		h.deps.Log.Info("bluetooth output paired", "id", output)
	case dev.On:
		h.failed(dev, err)
	default: // switched off while it paired: the row says nothing
	}

	h.look()
}

// forgetPairing removes the pairing of the Bluetooth output id, in the background. The
// caller holds mu.
func (h *Hub) forgetPairing(output string) {
	addr := btAddr(output)

	safego.Go("outputs.btforget", func() {
		ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
		defer cancel()

		err := h.deps.ForgetBluetooth(ctx, addr)
		if err != nil {
			h.deps.Log.Warn("bluetooth output not unpaired", "id", output, "err", err)
		}
	})
}

// dial opens a session with open for output id and sets its volume before any sound.
func (h *Hub) dial(
	parent context.Context, output string, open func(context.Context) (Session, error),
	level int, timeout time.Duration,
) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	session, err := open(ctx)
	if err == nil {
		err = volumeAtOpen(ctx, output, session, level)
		if err != nil {
			session.Close()
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	dev := h.devices[output]
	redial := dev.endDial()

	switch {
	case dev == nil || !dev.On || dev.session != nil || parent.Err() != nil || h.occupied(output, dev) || redial:
		// Switched off, forgotten or served by another dial meanwhile, soundtapd is going
		// (closeAll may have gone by already), or another device turned out to be at the
		// address. Or a search found it takes another AirPlay than this call: called again
		// at once (retake).
		if err == nil {
			safego.Go("outputs.close", session.Close)
		}

		if dev == nil && kindOf(output) == multiroom.KindBluetooth {
			// The dial may have paired it after Forget unpaired it.
			h.forgetPairing(output) //nolint:contextcheck // the unpairing outlives this call
		}
	case err == nil:
		dev.start(session)
		h.heardAtStart(dev)

		if now := dev.level(); now != level {
			// The volume moved while the session opened.
			safego.Go("outputs.volume", func() { _ = session.SetVolume(context.WithoutCancel(ctx), now) })
		}

		h.deps.Log.Info("output plays along", "id", output)
	default:
		h.failed(dev, err)
	}

	h.look()
}

// volumeAtOpen sets the volume of output's session, just opened, before any sound. A Cast
// session set it at its start, leaving a mute the device had (followMute).
func volumeAtOpen(ctx context.Context, output string, session Session, level int) error {
	if kindOf(output) == multiroom.KindCast {
		return nil
	}

	return session.SetVolume(ctx, level) //nolint:wrapcheck // dial tells the errors apart
}

// endDial marks the call of dev, if it is still there, as over, and reports whether a
// search found meanwhile that it takes another AirPlay (retake): the session that call
// opened is then not kept. The caller holds the hub's mu.
func (dev *device) endDial() bool {
	if dev == nil {
		return false
	}

	redial := dev.redial
	dev.dialing, dev.redial = false, false

	return redial
}

// failed takes in a call or a pairing with dev that did not succeed. The caller holds mu.
func (h *Hub) failed(dev *device, err error) {
	switch {
	case errors.Is(err, raop.ErrRefused) || errors.Is(err, cast.ErrRefused) || errors.Is(err, btout.ErrRefused):
		dev.On, dev.state, h.dirty = false, StateRefused, true
		h.deps.Log.Info("output refuses", "id", dev.ID, "err", err)
	case errors.Is(err, raop.ErrBusy) || errors.Is(err, cast.ErrBusy):
		// Tried again: it is free once the other sender stops, and after a soundtapd that
		// died it is this speaker's own last session the receiver still holds.
		dev.state, dev.retry = StateBusy, h.deps.Now().Add(dev.backoff(busyRetryAfter))
		h.logMiss(dev, "output is busy")
	default:
		dev.state, dev.retry = StateUnreachable, h.deps.Now().Add(dev.backoff(dev.retryAfter()))
		h.logMiss(dev, "output does not answer", "err", err)
	}
}

// logMiss logs a failed call once per outage: the first failure in a row, at info, and the
// ones after it at debug. The caller holds mu.
func (h *Hub) logMiss(dev *device, msg string, args ...any) {
	log := h.deps.Log.Debug
	if dev.misses == 1 {
		log = h.deps.Log.Info
	}

	log(msg, append([]any{"id", dev.ID}, args...)...)
}
