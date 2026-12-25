// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package outputs plays what this speaker plays on devices of another kind: AirPlay
// speakers of other makers and Cast devices. Each is a row in the multiroom list with its
// own switch, volume and delay, kept in one file. See ADRs 0152 and 0153.
package outputs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/cast"
	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/raop"
)

const (
	// MaxOn is how many outputs play along at once. Each costs an uncompressed stream of
	// 1.4 Mbit/s (AirPlay, after a resampler) or 1.5 Mbit/s (Cast) on the speaker's Wi-Fi.
	MaxOn = 4
	// MaxDelayMS bounds an output's delay to either side.
	MaxDelayMS = 1000
	// defaultPercent is the volume an output starts at. Its own volume is unknown and a
	// session sets one at its start: low is the safe guess.
	defaultPercent = 20
	percentMax     = 100
	// maxSaved bounds what is read back from the outputs file.
	maxSaved = 32
	fileMode = 0o600
	// findLease is how long one Find keeps the network being searched.
	findLease = 30 * time.Second
)

// The states of an output in the list. One that is switched off has none, unless it was
// switched off for it: refused or lost.
const (
	StateIdle        = "idle"        // on, and nothing plays: the output is left free
	StateConnecting  = "connecting"  //
	StatePlaying     = "playing"     //
	StateLate        = "late"        // plays, later than the group: a Cast device's own buffer
	StateUnreachable = "unreachable" // tried again while sound plays
	StateRefused     = "refused"     // it wants a password or encryption this speaker has not
	StateBusy        = "busy"        // something else plays on it; tried again
	StateLost        = "lost"        // it hung up: something else took it
	StateMoved       = "moved"       // found at another address; off until switched on there
)

// ErrFull answers a switch-on past MaxOn.
var ErrFull = errors.New("no more outputs can play along")

// ErrDelay answers a delay past MaxDelayMS.
var ErrDelay = errors.New("delay out of range")

// Device is one output as the outputs file keeps it.
type Device struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Addr is where it was switched on; a search that finds it elsewhere does not follow
	// (moved).
	Addr      netip.AddrPort `json:"addr"`
	AuthSetup bool           `json:"authSetup"`
	On        bool           `json:"on"`
	Percent   int            `json:"percent"`
	Muted     bool           `json:"muted"`
	DelayMS   int            `json:"delayMs"`
}

// level is the volume a session is given: 0 mutes.
func (d *Device) level() int {
	if d.Muted {
		return 0
	}

	return d.Percent
}

// saved is the outputs file.
type saved struct {
	Devices []Device `json:"devices"`
}

// Session is one open connection to an output (raop.Sender, cast.Session).
type Session interface {
	Write(pcm []byte, lead time.Duration)
	SetVolume(ctx context.Context, percent int) error
	Done() <-chan struct{}
	// HungUp reports, after Done, that the receiver ended the session itself.
	HungUp() bool
	Close()
}

// Deps is what a Hub works with.
type Deps struct {
	// Path is the outputs file; "" keeps nothing.
	Path string
	// SoundDelay is how long after the Mixer hands a block over this speaker sounds it:
	// the leader's delay and what lies behind it.
	SoundDelay func() time.Duration
	// Hold reports that the mix is not this speaker's to pass on: it follows another
	// speaker, whose outputs are that speaker's business. Asked once a second while an
	// output is on.
	Hold func() bool
	// Changed is called after Active has changed.
	Changed func()
	// Scan lists the instances of an mDNS service type on the home network; nil finds
	// none.
	Scan func(ctx context.Context, serviceType string) ([]mdns.Instance, error)
	// Ours reports whether the address is a SoundTap speaker's, this one included.
	Ours func(addr netip.Addr) bool
	// Dial opens a session with an AirPlay receiver; nil is raop.Dial.
	Dial func(ctx context.Context, receiver raop.Receiver) (Session, error)
	// DialCast opens a session with a Cast device at percent of its volume; nil is
	// cast.Dial.
	DialCast func(ctx context.Context, addr netip.AddrPort, percent int) (Session, error)
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	Log *slog.Logger
}

// device is an output and what its connection does.
type device struct {
	Device

	state     string
	session   Session
	resampler *audio.Resampler
	dialing   bool
	retry     time.Time // no dial before this
	// moved is where a search found it since, not followed: anybody on the network can
	// announce an output's id. Switching it on again takes it.
	moved netip.AddrPort
	// The delay line: the session is fed the block next, which is hold blocks behind the
	// newest; fed is false until the first one.
	hold int
	next uint64
	fed  bool
}

// Hub is the outputs of one speaker.
type Hub struct {
	deps Deps
	ring ring
	// live tells TapMix that somebody wants the mix.
	live atomic.Bool
	wake chan struct{} // blocks came in
	poke chan struct{} // something changed: look now

	mu       sync.Mutex
	devices  map[string]*device
	found    map[string]Device // the last search, by id
	lease    time.Time         // searching is wanted until then
	scanned  time.Time
	scanning bool
	held     bool
	dirty    bool // the file is behind
	active   bool // what Changed was last called for
	scratch  [audio.BlockBytes]byte

	// saveMu holds a write of the file, and closed (Close) stops the next ones.
	saveMu sync.Mutex
	closed bool
}

// Write writes devices as the outputs file at path.
func Write(path string, devices []Device) error {
	err := atomicjson.Write(path, saved{Devices: devices}, fileMode)
	if err != nil {
		return fmt.Errorf("outputs: %w", err)
	}

	return nil
}

// New is the hub with the outputs deps.Path holds.
func New(deps Deps) *Hub { //nolint:gocritic // hugeParam: one call at start
	if deps.Now == nil {
		deps.Now = time.Now
	}

	if deps.Dial == nil {
		deps.Dial = func(ctx context.Context, receiver raop.Receiver) (Session, error) {
			sender, err := raop.Dial(ctx, receiver, deps.Log)
			if err != nil {
				return nil, err //nolint:wrapcheck // raop's errors are what dial tells apart
			}

			return sender, nil
		}
	}

	if deps.DialCast == nil {
		deps.DialCast = func(ctx context.Context, addr netip.AddrPort, percent int) (Session, error) {
			session, err := cast.Dial(ctx, addr, percent)
			if err != nil {
				return nil, err //nolint:wrapcheck // cast's errors are what dial tells apart
			}

			return session, nil
		}
	}

	hub := &Hub{
		deps: deps, wake: make(chan struct{}, 1), poke: make(chan struct{}, 1),
		devices: map[string]*device{}, found: map[string]Device{},
	}
	hub.load()
	hub.refreshLive()

	return hub
}

// Active reports whether an output is on and may play: the speaker then keeps its mix
// tapped and its own sound delayed, as for a follower.
func (h *Hub) Active() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.activeLocked()
}

// Has reports whether id is an output: a kept one or one the last search found.
func (h *Hub) Has(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	_, kept := h.devices[id]
	_, found := h.found[id]

	return kept || found
}

// Find keeps the home network searched for outputs for a while. The page calls it while
// its list is open.
func (h *Hub) Find() {
	h.mu.Lock()

	now := h.deps.Now()
	if !now.Before(h.lease) {
		h.scanned = time.Time{} // a list that opens does not wait for the next round

		// What the last search found besides the kept outputs may have left since: the
		// list shows it again once the search it starts here finds it.
		for id := range h.found {
			if _, kept := h.devices[id]; !kept {
				delete(h.found, id)
			}
		}
	}

	h.lease = now.Add(findLease)
	h.mu.Unlock()
	h.look()
}

// Rows are the outputs as rows of the multiroom list: the kept ones, then what the last
// search found besides.
func (h *Hub) Rows() []multiroom.Client {
	h.mu.Lock()
	defer h.mu.Unlock()

	rows := make([]multiroom.Client, 0, len(h.devices)+len(h.found))

	for id, dev := range h.devices {
		_, found := h.found[id]
		rows = append(rows, row(&dev.Device, dev.state, found || dev.session != nil))
	}

	for id := range h.found {
		if _, kept := h.devices[id]; !kept {
			dev := h.found[id]
			rows = append(rows, row(&dev, "", true))
		}
	}

	slices.SortFunc(rows, func(a, b multiroom.Client) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})

	return rows
}

// Devices are the kept outputs, as the outputs file holds them.
func (h *Hub) Devices() []Device {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.devicesLocked()
}

// SetMember switches an output on or off. One that is found and not kept yet is kept from
// then on.
//
//nolint:revive // flag-parameter: member is the row's switch, as the API has it
func (h *Hub) SetMember(output string, member bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if _, kept := h.devices[output]; !kept && !member {
		if _, found := h.found[output]; found {
			return nil
		}
	}

	dev, err := h.keepDevice(output)
	if err != nil {
		return err
	}

	if member && dev.On {
		return nil // already on: its state and any retry stand
	}

	if member && h.countOn() >= MaxOn {
		return ErrFull
	}

	dev.On, dev.state, dev.retry = member, "", time.Time{}

	switch {
	case member && dev.moved.IsValid():
		// Switched on where it was found since: the user takes the new address.
		dev.Addr, dev.moved, dev.state = dev.moved, netip.AddrPort{}, StateIdle
	case member:
		dev.state = StateIdle
	case dev.moved.IsValid():
		release(dev)

		dev.state = StateMoved
	default:
		release(dev)
	}

	h.changed()

	return nil
}

// SetVolume sets an output's own volume, which a session passes on at once.
func (h *Hub) SetVolume(ctx context.Context, output string, percent int, muted bool) error {
	h.mu.Lock()

	dev, err := h.keepDevice(output)
	if err != nil {
		h.mu.Unlock()

		return err
	}

	dev.Percent, dev.Muted = percent, muted
	session, level := dev.session, dev.level()
	h.dirty = true // written at the next look: a drag of the slider is one write a second
	h.mu.Unlock()

	if session != nil {
		err = session.SetVolume(ctx, level)
		if err != nil {
			// Kept all the same; a session that is gone shows as lost.
			h.deps.Log.Info("output volume not set", "id", output, "err", err)
		}
	}

	return nil
}

// SetDelay sets how much later (or, negative, earlier) than the group an output plays.
func (h *Hub) SetDelay(output string, delayMS int) error {
	if delayMS < -MaxDelayMS || delayMS > MaxDelayMS {
		return ErrDelay
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	dev, err := h.keepDevice(output)
	if err != nil {
		return err
	}

	dev.DelayMS = delayMS

	h.changed()

	return nil
}

// Forget drops a kept output that is gone. One that is still there stays: it would be
// back in the list at the next search.
func (h *Hub) Forget(output string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	dev, kept := h.devices[output]
	if !kept {
		return multiroom.ErrNoClient
	}

	if _, found := h.found[output]; found || dev.session != nil {
		return multiroom.ErrClientConnected
	}

	delete(h.devices, output)
	h.changed()

	return nil
}

// Close stops the writes of the outputs file, so a factory reset that removes it cannot have
// it written back before the restart; a write under way ends first. The outputs play on.
func (h *Hub) Close() error {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()

	h.closed = true

	return nil
}

// devicesLocked is Devices for a caller that holds mu.
func (h *Hub) devicesLocked() []Device {
	devices := make([]Device, 0, len(h.devices))
	for _, dev := range h.devices {
		devices = append(devices, dev.Device)
	}

	slices.SortFunc(devices, func(a, b Device) int { return cmp.Compare(a.ID, b.ID) })

	return devices
}

// load reads the outputs file, and keeps of it only what this code could have written.
func (h *Hub) load() {
	if h.deps.Path == "" {
		return
	}

	var file saved

	err := atomicjson.Load(h.deps.Path, &file)
	atomicjson.LogLoad(h.deps.Log, "outputs", h.deps.Path, err)

	switchedOn := 0

	for i := range file.Devices {
		dev := file.Devices[i]

		_, known := h.devices[dev.ID]
		if known || len(h.devices) == maxSaved || !idRE.MatchString(dev.ID) || dev.Kind != kindOf(dev.ID) {
			continue
		}

		dev.Name = cleanName(dev.Name)
		dev.Percent = min(max(dev.Percent, 0), percentMax)
		dev.DelayMS = min(max(dev.DelayMS, -MaxDelayMS), MaxDelayMS)

		if !home(dev.Addr) {
			dev.Addr = netip.AddrPort{}
		}

		if dev.On {
			switchedOn++
		}

		dev.On = dev.On && switchedOn <= MaxOn
		entry := &device{Device: dev}

		if dev.On {
			entry.state = StateIdle
		}

		h.devices[dev.ID] = entry
	}
}

// keepDevice is the kept output id, which one that was only found becomes. The caller
// holds mu.
func (h *Hub) keepDevice(output string) (*device, error) {
	if dev, kept := h.devices[output]; kept {
		return dev, nil
	}

	found, ok := h.found[output]
	if !ok || len(h.devices) >= maxSaved {
		return nil, multiroom.ErrNoClient
	}

	dev := &device{Device: found}
	h.devices[output] = dev

	return dev, nil
}

// changed marks the file as behind and has the hub look now. The caller holds mu.
func (h *Hub) changed() {
	h.dirty = true
	h.refreshLive()
	h.look()
}

// refreshLive tells TapMix whether the mix is wanted, and returns it. When it becomes
// wanted the ring starts afresh: what it still holds is from before, and must not play.
// The caller holds mu, or is New.
func (h *Hub) refreshLive() bool {
	active := h.activeLocked()
	if active && !h.live.Load() {
		h.ring.restart()
	}

	h.live.Store(active)

	return active
}

// look wakes Run for a look out of turn.
func (h *Hub) look() {
	select {
	case h.poke <- struct{}{}:
	default:
	}
}

// activeLocked is Active for a caller that holds mu.
func (h *Hub) activeLocked() bool { return !h.held && h.countOn() > 0 }

// countOn is how many outputs are switched on. The caller holds mu.
func (h *Hub) countOn() int {
	count := 0

	for _, dev := range h.devices {
		if dev.On {
			count++
		}
	}

	return count
}

// save writes the outputs file. Only Run calls it.
func (h *Hub) save() {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()

	if h.closed {
		return
	}

	// One look: a change that lands after it marks the file behind again.
	h.mu.Lock()
	devices := h.devicesLocked()
	h.dirty = false
	h.mu.Unlock()

	if h.deps.Path == "" {
		return
	}

	err := Write(h.deps.Path, devices)
	if err != nil {
		h.deps.Log.Warn("outputs not saved", "err", err)
	}
}

// row is an output as a row of the multiroom list.
func row(dev *Device, state string, connected bool) multiroom.Client {
	address := ""
	if dev.Addr.IsValid() {
		address = dev.Addr.Addr().String()
	}

	return multiroom.Client{
		ID: dev.ID, Kind: dev.Kind, Name: dev.Name, IP: address,
		Percent: dev.Percent, Muted: dev.Muted, Member: dev.On, Connected: connected,
		State: state, DelayMS: dev.DelayMS,
	}
}
