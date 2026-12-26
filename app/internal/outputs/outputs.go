// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package outputs plays what this speaker plays on devices of another kind: AirPlay
// speakers of other makers, Cast devices and Bluetooth speakers. Each is a row in the
// multiroom list with its own switch, volume and delay, kept in one file. See ADRs 0152 to
// 0154.
package outputs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/btout"
	"github.com/stein155/soundtap/app/internal/cast"
	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/raop"
	"github.com/stein155/soundtap/app/internal/safego"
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
	// btFoundFor is how long a Bluetooth device a search found can be switched on: BlueZ
	// forgets a device it found and did not pair 30 s after the search.
	btFoundFor = 30 * time.Second
	// btScanTimeout bounds one Bluetooth search.
	btScanTimeout = btout.ScanTime + 15*time.Second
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
	StatePhone       = "phone"       // a Bluetooth output rests while a phone plays to this speaker
)

// ErrFull answers a switch-on past MaxOn.
var ErrFull = errors.New("no more outputs can play along")

// ErrDelay answers a delay past MaxDelayMS.
var ErrDelay = errors.New("delay out of range")

// ErrNoBluetooth answers a Bluetooth search on a speaker that has no Bluetooth to send with.
var ErrNoBluetooth = errors.New("this speaker cannot play to Bluetooth devices")

// ErrOneBluetooth answers switching on a second Bluetooth output: one radio, one stream.
var ErrOneBluetooth = errors.New("one Bluetooth device plays along at a time")

// Device is one output as the outputs file keeps it.
type Device struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Addr is where it was switched on; a search that finds it elsewhere does not follow
	// (moved).
	Addr      netip.AddrPort `json:"addr"`
	AuthSetup bool           `json:"authSetup"`
	AirPlay2  bool           `json:"airPlay2"`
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

// Session is one open connection to an output (raop.Sender, cast.Session, btout.Session).
type Session interface {
	Write(pcm []byte, lead time.Duration)
	SetVolume(ctx context.Context, percent int) error
	Done() <-chan struct{}
	// HungUp reports, after Done, that the receiver ended the session itself.
	HungUp() bool
	// Err is, after Done, why the session ended, for the log. After Close it is nil or what
	// the closing caused.
	Err() error
	Close()
}

// Deps is what a Hub works with.
type Deps struct {
	// Path is the outputs file; "" keeps nothing.
	Path string
	// OffAtStart has every output start switched off, kept with its volume and delay: one
	// switched on before plays along only once switched on again.
	OffAtStart bool
	// SoundDelay is how long after the Mixer hands a block over this speaker sounds it:
	// the leader's delay and what lies behind it.
	SoundDelay func() time.Duration
	// Hold reports that the mix is not this speaker's to pass on: it follows another
	// speaker, whose outputs are that speaker's business, or its alarm rings, which wakes
	// its own room only. Asked once a second while an output is on.
	Hold func() bool
	// Changed is called after Active has changed.
	Changed func()
	// Scan lists the instances of an mDNS service type on the home network; nil finds
	// none.
	Scan func(ctx context.Context, serviceType string) ([]mdns.Instance, error)
	// Ours reports whether a SoundTap speaker, this one included, is at addr or reports the
	// MAC device id deviceID, which names its AirPlay receiver ("" for none).
	Ours func(addr netip.Addr, deviceID string) bool
	// Dial opens a session with an AirPlay receiver; nil is raop.Dial.
	Dial func(ctx context.Context, receiver raop.Receiver) (Session, error)
	// DialCast opens a session with a Cast device at percent of its volume; nil is
	// cast.Dial.
	DialCast func(ctx context.Context, addr netip.AddrPort, percent int) (Session, error)
	// DialBluetooth pairs if need be with the Bluetooth device at addr and opens a session
	// with it; PairBluetooth only pairs, at once when a found device is switched on, while
	// BlueZ still knows it from the search; ScanBluetooth searches for such devices that are
	// not paired, and ForgetBluetooth removes a pairing. All nil on a speaker without
	// Bluetooth to send with: it then has no outputs of that kind (btout.Stack).
	DialBluetooth   func(ctx context.Context, addr string) (Session, error)
	PairBluetooth   func(ctx context.Context, addr string) error
	ScanBluetooth   func(ctx context.Context) ([]btout.Found, error)
	ForgetBluetooth func(ctx context.Context, addr string) error
	// PhonePlays reports that Bluetooth is this speaker's source: a phone plays to it, and
	// a Bluetooth output rests meanwhile (ADR 0154: one role at a time). Asked once a
	// second while a Bluetooth output is on.
	PhonePlays func() bool
	// KeptBluetooth is told the addresses of the kept Bluetooth outputs at start and after
	// the file is written: bt.sh starts the source role while there are any.
	KeptBluetooth func(addrs []string)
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
	// unpaired is a Bluetooth device kept from a search and not paired yet: it is paired
	// before anything plays (ADR 0154). One loaded from the file was paired before.
	unpaired bool
	retry    time.Time // no dial before this
	misses   int       // calls in a row that failed: each doubles the pause (backoff)
	// away is set by a call that failed or an address it lacks, and cleared once one plays
	// or it is switched on:
	// the output counts for nothing but the tap meanwhile (timedLocked). A search that
	// finds it again resets misses, not this.
	away bool
	// moved is where a search found it since, not followed: anybody on the network can
	// announce an output's id. Switching it on again takes it.
	moved netip.AddrPort
	// takenScans is the searches in a row that found another device at its address.
	takenScans int
	// followed is set while its mute is what the device said of itself (followMute), not
	// what was asked here: a Cast device's own controls muted or unmuted it. The next
	// session then leaves the device's mute as it is. A restart forgets it: the row's mute
	// then counts, the side that makes no sound.
	followed bool
	// dialMuted is the row's mute when the last call started: one asked while it connects is
	// the owner's, and comes before what the device said at the start.
	dialMuted bool
	// redial is set when a search found that it takes another AirPlay while a call went
	// out with the old one: the session that call opens is not kept.
	redial bool
	// searched is set once a search found it since the start: until then, the AirPlay it
	// was called with is what its file says (unsearched).
	searched bool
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

	mu      sync.Mutex
	devices map[string]*device
	found   map[string]Device // the last search, by id
	// seenAt is every id the last search found at each address, those found leaves out too.
	seenAt map[netip.Addr][]string
	// btFound is what the last Bluetooth search found, until btFoundUntil.
	btFound      map[string]Device
	btFoundUntil time.Time
	btScanning   bool
	phone        bool      // a phone plays: Bluetooth outputs rest
	lease        time.Time // searching is wanted until then
	scanned      time.Time
	scanning     bool
	// searches is the searches in a row for an output that stays away: each doubles the
	// pause before the next, up to searchMost.
	searches int
	// check asks for a search before an output is called after a rest (checkAfter).
	check   bool
	held    bool
	dirty   bool // the file is behind
	active  bool // what Changed was last called for
	scratch [audio.BlockBytes]byte

	// saveMu holds a write of the file, and closed (Close) stops the next ones.
	saveMu sync.Mutex
	closed bool
	// loadErr is what load found wrong with the file. When it wraps atomicjson.ErrUnreadable
	// the file is not written: it may still hold the owner's outputs, and a write would
	// replace them with what this start knows.
	loadErr error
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
		devices: map[string]*device{}, found: map[string]Device{}, btFound: map[string]Device{},
	}
	hub.load()
	hub.refreshLive()

	return hub
}

// Active reports whether an output is on, may play and answers: the speaker then delays
// its own sound for it, as for a follower. One that does not answer has the mix tapped
// still, to be called again, but counts for nothing else until it plays.
func (h *Hub) Active() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.timedLocked()
}

// Has reports whether id is an output: a kept one or one the last search found.
func (h *Hub) Has(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	_, kept := h.devices[id]
	_, found := h.foundLocked(id)

	return kept || found
}

// FindBluetooth searches for Bluetooth speakers and headphones in pairing mode for
// btout.ScanTime; what it finds comes in the list as rows to switch on, which pairs them.
// A search that runs already is not started again.
func (h *Hub) FindBluetooth() error {
	if h.deps.ScanBluetooth == nil {
		return ErrNoBluetooth
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.btScanning {
		return nil
	}

	h.btScanning = true

	safego.Go("outputs.btscan", h.scanBluetooth)

	return nil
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

	// Discovery may have learnt of a speaker since the search.
	h.dropSpeakers()

	rows := make([]multiroom.Client, 0, len(h.devices)+len(h.found))

	for id, dev := range h.devices {
		_, found := h.found[id]
		// A paired Bluetooth device is there for as long as it is paired: whether it is
		// in range shows when it is called.
		there := found || dev.session != nil || dev.Kind == multiroom.KindBluetooth
		rows = append(rows, row(&dev.Device, dev.state, there))
	}

	for _, list := range []map[string]Device{h.found, h.btFound} {
		for id := range list {
			dev, found := h.foundLocked(id)
			if _, kept := h.devices[id]; !kept && found && dev.Kind == list[id].Kind {
				rows = append(rows, row(&dev, "", true))
			}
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

	_, kept := h.devices[output]
	if !kept && !member {
		if _, found := h.foundLocked(output); found {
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

	if member {
		err = h.refuseOn(dev)
		if err != nil {
			if !kept {
				// It stays a found row: kept, a Bluetooth device would outlive BlueZ's
				// memory of it unpaired, and never pair when switched on later.
				delete(h.devices, output)
			}

			return err
		}
	}

	dev.On, dev.state, dev.retry, dev.misses, dev.away = member, "", time.Time{}, 0, false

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

	// A mute or unmute on the device that the row did not show yet is taken first, and
	// stands: whoever asked did not know of it, such as a step of the sleep timer's fade.
	// Otherwise what is asked counts: the slider unmutes a device muted on its own controls
	// and sends the level, as the row's mute button does (owner, 2026-12-26).
	if !h.followMute(dev) {
		dev.Muted, dev.followed = muted, false
	}

	dev.Percent = percent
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
// back in the list at the next search. A Bluetooth output is forgotten whenever it is
// asked, and its pairing goes with it: it comes back only when it is paired again.
func (h *Hub) Forget(output string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	dev, kept := h.devices[output]
	if !kept {
		// A Bluetooth device only found is not paired: forgetting it takes it off the list.
		if _, found := h.btFound[output]; found {
			delete(h.btFound, output)

			return nil
		}

		return multiroom.ErrNoClient
	}

	if dev.Kind == multiroom.KindBluetooth {
		release(dev)
		delete(h.devices, output)
		h.changed()
		h.forgetPairing(output)

		return nil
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

// LoadErr is what opening the outputs file found wrong with it, nil when it read or was
// absent.
func (h *Hub) LoadErr() error { return h.loadErr }

// BluetoothAddrs are the addresses of the kept Bluetooth outputs, AA:BB:CC:DD:EE:FF.
func (h *Hub) BluetoothAddrs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.btAddrsLocked()
}

// IsBluetooth reports whether addr is a kept Bluetooth output's: a device the speaker
// plays to, not a phone.
func (h *Hub) IsBluetooth(addr string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	_, kept := h.devices[btIDPrefix+strings.ToLower(strings.ReplaceAll(addr, ":", ""))]

	return kept
}

// mutes is a session whose device says when it is muted or unmuted (cast.Session).
type mutes interface {
	Muted() (bool, bool)
}

// followMute takes a mute or unmute the device of dev says it had as the row's own (owner,
// 2026-12-26), and reports whether the row changed. The caller holds mu.
func (h *Hub) followMute(dev *device) bool {
	session, ok := dev.session.(mutes)
	if !ok {
		return false
	}

	muted, news := session.Muted()
	if !news || muted == dev.Muted {
		return false
	}

	dev.Muted, dev.followed, h.dirty = muted, true, true

	return true
}

// heardAtStart takes in what the session of dev, just opened, says of its device's mute. A
// mute or unmute asked while it connected is the owner's, and comes after it. The caller
// holds mu.
func (h *Hub) heardAtStart(dev *device) {
	if heard, ok := dev.session.(mutes); ok && dev.Muted != dev.dialMuted {
		_, _ = heard.Muted()
	}

	h.followMute(dev)
}

// refuseOn tells why dev may not be switched on now: the limit is reached, or it is a
// Bluetooth device while another one plays. The caller holds mu.
func (h *Hub) refuseOn(dev *device) error {
	if h.countOn() >= MaxOn {
		return ErrFull
	}

	if dev.Kind == multiroom.KindBluetooth && h.bluetoothOn() {
		return ErrOneBluetooth
	}

	return nil
}

// foundLocked is the output id as a search found it: the network's last, or a Bluetooth
// search's while BlueZ still knows what it found. The caller holds mu.
func (h *Hub) foundLocked(id string) (Device, bool) {
	if dev, ok := h.found[id]; ok {
		return dev, true
	}

	dev, ok := h.btFound[id]

	return dev, ok && h.deps.Now().Before(h.btFoundUntil)
}

// scanBluetooth is one Bluetooth search, which replaces what the last one found.
func (h *Hub) scanBluetooth() {
	ctx, cancel := context.WithTimeout(context.Background(), btScanTimeout)
	defer cancel()

	found, err := h.deps.ScanBluetooth(ctx)

	h.mu.Lock()
	defer h.mu.Unlock()

	h.btScanning = false

	if err != nil {
		h.deps.Log.Info("bluetooth search failed", "err", err)

		return
	}

	h.btFound, h.btFoundUntil = map[string]Device{}, h.deps.Now().Add(btFoundFor)

	for _, dev := range found {
		output := btIDPrefix + strings.ToLower(strings.ReplaceAll(dev.Addr, ":", ""))
		name := multiroom.CleanName(dev.Name)

		if !idRE.MatchString(output) {
			continue
		}

		if name == "" {
			name = dev.Addr
		}

		h.btFound[output] = Device{ID: output, Kind: multiroom.KindBluetooth, Name: name, Percent: defaultPercent}

		if dev := h.devices[output]; dev != nil {
			// Kept and listed, so not paired: it is paired while BlueZ knows it, at once
			// when it is on, not after a pause that grew while it did not answer.
			dev.unpaired, dev.retry, dev.misses = true, time.Time{}, 0

			h.look()
		}
	}
}

// bluetoothOn reports whether a Bluetooth output is switched on. The caller holds mu.
func (h *Hub) bluetoothOn() bool {
	for _, dev := range h.devices {
		if dev.On && dev.Kind == multiroom.KindBluetooth {
			return true
		}
	}

	return false
}

func (h *Hub) btAddrsLocked() []string {
	addrs := []string{}

	for id, dev := range h.devices {
		if dev.Kind == multiroom.KindBluetooth {
			addrs = append(addrs, btAddr(id))
		}
	}

	slices.Sort(addrs)

	return addrs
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

	h.loadErr = atomicjson.Load(h.deps.Path, &file)
	atomicjson.LogLoad(h.deps.Log, "outputs", h.deps.Path, h.loadErr)

	switchedOn := 0

	for i := range file.Devices {
		dev := file.Devices[i]

		_, known := h.devices[dev.ID]
		if known || len(h.devices) == maxSaved || !idRE.MatchString(dev.ID) || dev.Kind != kindOf(dev.ID) {
			continue
		}

		if dev.Kind == multiroom.KindBluetooth && h.deps.DialBluetooth == nil {
			continue // a file from a speaker with Bluetooth, read on one without
		}

		dev.Name = multiroom.CleanName(dev.Name)
		dev.Percent = min(max(dev.Percent, 0), percentMax)
		dev.DelayMS = min(max(dev.DelayMS, -MaxDelayMS), MaxDelayMS)

		if !home(dev.Addr) {
			dev.Addr = netip.AddrPort{}
		}

		if dev.On {
			switchedOn++
		}

		dev.On = dev.On && switchedOn <= MaxOn && !h.deps.OffAtStart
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

	found, ok := h.foundLocked(output)
	if !ok || len(h.devices) >= maxSaved {
		return nil, multiroom.ErrNoClient
	}

	dev := &device{Device: found, unpaired: found.Kind == multiroom.KindBluetooth}
	h.devices[output] = dev

	return dev, nil
}

// changed marks the file as behind and has the hub look now. The caller holds mu.
func (h *Hub) changed() {
	h.dirty = true
	h.refreshLive()
	h.look()
}

// refreshLive tells TapMix whether the mix is wanted. When it becomes wanted the ring
// starts afresh: what it still holds is from before, and must not play. The caller holds
// mu, or is New.
func (h *Hub) refreshLive() {
	active := h.activeLocked()
	if active && !h.live.Load() {
		h.ring.restart()
	}

	h.live.Store(active)
}

// look wakes Run for a look out of turn.
func (h *Hub) look() {
	select {
	case h.poke <- struct{}{}:
	default:
	}
}

// activeLocked reports whether an output is on and may play, for a caller that holds mu:
// the mix is then tapped for it. A Bluetooth output that rests while a phone plays does not
// count: the phone's sound would be delayed for nobody.
func (h *Hub) activeLocked() bool {
	if h.held {
		return false
	}

	for _, dev := range h.devices {
		if dev.On && (!h.phone || dev.Kind != multiroom.KindBluetooth) {
			return true
		}
	}

	return false
}

// timedLocked is Active for a caller that holds mu. An output that did not answer the last
// call is left out until it plays again, also while it is called again: the speaker held
// its own sound about a second back for a device that was gone (owner, 2026-12-26).
func (h *Hub) timedLocked() bool {
	if h.held {
		return false
	}

	for _, dev := range h.devices {
		answers := dev.session != nil || !dev.away
		if dev.On && answers && (!h.phone || dev.Kind != multiroom.KindBluetooth) {
			return true
		}
	}

	return false
}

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
	devices, addrs := h.devicesLocked(), h.btAddrsLocked()
	h.dirty = false
	h.mu.Unlock()

	if h.deps.Path != "" && !errors.Is(h.loadErr, atomicjson.ErrUnreadable) {
		err := Write(h.deps.Path, devices)
		if err != nil {
			h.deps.Log.Warn("outputs not saved", "err", err)
		}
	}

	if h.deps.KeptBluetooth != nil {
		h.deps.KeptBluetooth(addrs)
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
