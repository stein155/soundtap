// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package outputs

import (
	"context"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/multiroom"
)

// What the outputs announce themselves as: a classic AirPlay receiver named
// "<MAC>@<name>", and a Cast device with its id and name in the TXT record.
const (
	raopService = "_raop._tcp"
	castService = "_googlecast._tcp"
)

const (
	idPrefix     = "airplay-"
	castIDPrefix = "cast-"
	// btIDPrefix names a Bluetooth output by its device address, colons left out.
	btIDPrefix = "bluetooth-"
	// soundTapModel is the model a SoundTap speaker's own AirPlay receiver announces
	// (home_model in os/overlay/etc/shairport-sync.conf). A speaker plays along as a
	// speaker, not as an output of another one.
	soundTapModel = "AirPlaySpeaker1,1"
	// The encryption types of the et record this sender can do: none, and none after the
	// auth-setup step.
	encryptionNone = "0"
	encryptionMFi  = "4"
	// The features (ft) a receiver needs for the AirPlay 2 sender: transient pairing (bit 48)
	// and a PTP clock (bit 41). Without them it plays classic AirPlay. See ADR 0159.
	featuresAirPlay2 = 1<<48 | 1<<41
	// scanEvery is the pause between two searches; scanTimeout bounds one.
	scanEvery   = 10 * time.Second
	scanTimeout = 10 * time.Second
	// searchMost bounds the pause between two searches for an output that stays away,
	// which doubles with each one: one that comes back elsewhere is found within it.
	searchMost = time.Minute
)

var (
	idRE     = regexp.MustCompile(`^(airplay-[0-9a-f]{12}|cast-[0-9a-f]{32}|bluetooth-[0-9a-f]{12})$`)
	macRE    = regexp.MustCompile(`^[0-9A-Fa-f]{12}$`)
	castIDRE = regexp.MustCompile(`^[0-9A-Fa-f]{32}$`)
)

// kindOf is the kind of output an id names.
func kindOf(id string) string {
	switch {
	case strings.HasPrefix(id, castIDPrefix):
		return multiroom.KindCast
	case strings.HasPrefix(id, btIDPrefix):
		return multiroom.KindBluetooth
	default:
		return multiroom.KindAirPlay
	}
}

// btAddr is the device address a Bluetooth output's id names: AA:BB:CC:DD:EE:FF.
func btAddr(id string) string {
	hex := strings.ToUpper(strings.TrimPrefix(id, btIDPrefix))

	var addr strings.Builder

	for i := 0; i+1 < len(hex); i += 2 {
		if i > 0 {
			addr.WriteByte(':')
		}

		addr.WriteString(hex[i : i+2])
	}

	return addr.String()
}

// home reports whether addr can be a device in the home: an IPv4 address of a private or
// link-local network. Anybody on the network can announce a name with any address; the
// speaker does not open a connection to the internet or to itself on the word of one.
func home(addr netip.AddrPort) bool {
	ip := addr.Addr()

	return addr.IsValid() && addr.Port() != 0 && ip.Is4() && (ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// receiver is the output behind one announced instance, and whether it is one this
// speaker can play on: not a SoundTap speaker, and open without a password or a key.
func (h *Hub) receiver(inst *mdns.Instance) (Device, bool) {
	mac, name, named := strings.Cut(inst.Name, "@")
	name = multiroom.CleanName(name)

	if !named || name == "" || !macRE.MatchString(mac) || !home(inst.Addr) {
		return Device{}, false
	}

	types := strings.Split(inst.TXT["et"], ",")
	dev := Device{
		ID: idPrefix + strings.ToLower(mac), Kind: multiroom.KindAirPlay, Name: name, Addr: inst.Addr,
		AuthSetup: slices.Contains(types, encryptionMFi), AirPlay2: airPlay2(inst.TXT["ft"]),
		Percent: defaultPercent,
	}

	if inst.TXT["am"] == soundTapModel || h.ours(&dev) {
		// An older version kept SoundTap speakers too. Only the one at the kept address is
		// forgotten: elsewhere the announcement may be another device's.
		if kept, ok := h.devices[dev.ID]; ok && kept.Addr.Addr() == dev.Addr.Addr() {
			h.forgetSpeaker(dev.ID)
		}

		return Device{}, false
	}

	if !slices.Contains(types, encryptionNone) || strings.EqualFold(inst.TXT["pw"], "true") {
		return Device{}, false
	}

	return dev, true
}

// airPlay2 is whether a receiver's features word, "0x<low 32 bits>,0x<high 32 bits>", has
// what the AirPlay 2 sender needs.
func airPlay2(word string) bool {
	low, high, ok := strings.Cut(word, ",")
	if !ok {
		return false
	}

	lo, errLow := strconv.ParseUint(low, 0, 32)
	hi, errHigh := strconv.ParseUint(high, 0, 32)

	return errLow == nil && errHigh == nil && (hi<<32|lo)&featuresAirPlay2 == featuresAirPlay2
}

// castDevice is the Cast device behind one announced instance, and whether this speaker
// can play on it: one in the home that is not a SoundTap speaker.
func (h *Hub) castDevice(inst *mdns.Instance) (Device, bool) {
	// A speaker group's id may come as a UUID with its dashes.
	castID, name := strings.ReplaceAll(inst.TXT["id"], "-", ""), multiroom.CleanName(inst.TXT["fn"])

	dev := Device{
		ID: castIDPrefix + strings.ToLower(castID), Kind: multiroom.KindCast, Name: name, Addr: inst.Addr,
		Percent: defaultPercent,
	}

	if !castIDRE.MatchString(castID) || name == "" || !home(inst.Addr) || h.ours(&dev) {
		return Device{}, false
	}

	return dev, true
}

// ours reports whether dev is a SoundTap speaker discovery knows of, this one included: at
// its address, or, an AirPlay receiver, by the MAC in its name, which is the MAC device id
// the speaker reports (airplay_device_id; its /api/info deviceId). A speaker plays along as
// a speaker, not as an output of another one. A Bluetooth output has neither to go by.
func (h *Hub) ours(dev *Device) bool { return h.speaker(dev, dev.Addr.Addr()) }

// named is ours by the MAC alone, for a kept output: its address is only where it was last
// seen, and may be a speaker's by now.
func (h *Hub) named(dev *Device) bool { return h.speaker(dev, netip.Addr{}) }

// speaker is ours and named: whether a speaker is at addr (if valid) or has dev's MAC.
func (h *Hub) speaker(dev *Device, addr netip.Addr) bool {
	deviceID := ""
	if mac, ok := strings.CutPrefix(dev.ID, idPrefix); ok {
		deviceID = strings.ToUpper(mac)
	}

	if h.deps.Ours == nil || !addr.IsValid() && deviceID == "" {
		return false
	}

	return h.deps.Ours(addr, deviceID)
}

// dropSpeakers forgets the outputs that turn out to be SoundTap speakers: one a search found
// before discovery knew of it, and one an older version kept, that by its MAC. The caller
// holds mu.
func (h *Hub) dropSpeakers() {
	for id, dev := range h.devices {
		if h.named(&dev.Device) {
			h.forgetSpeaker(id)
		}
	}

	for id, dev := range h.found {
		if h.ours(&dev) {
			delete(h.found, id)
		}
	}
}

// forgetSpeaker drops the kept output id, which is a SoundTap speaker, and ends its
// session. The caller holds mu.
func (h *Hub) forgetSpeaker(id string) {
	release(h.devices[id])
	delete(h.devices, id)
	h.deps.Log.Info("output is a SoundTap speaker, forgotten", "id", id)
	h.changed()
}

// addCasts adds to found the Cast devices among casts that are not AirPlay receivers too:
// not at an address in airplay, nor at a kept AirPlay receiver's. One already kept as a Cast
// device stays one, and the AirPlay receiver at its address is not listed besides, unless
// that is kept too. Each one is added to seenAt as well. The caller holds mu.
func (h *Hub) addCasts(
	found map[string]Device, airplay map[netip.Addr]bool, seenAt map[netip.Addr][]string, casts []mdns.Instance,
) {
	keptCast := map[netip.Addr]bool{}

	for _, dev := range h.devices {
		airplay[dev.Addr.Addr()] = airplay[dev.Addr.Addr()] || dev.Kind == multiroom.KindAirPlay
		keptCast[dev.Addr.Addr()] = keptCast[dev.Addr.Addr()] || dev.Kind == multiroom.KindCast
	}

	for id, dev := range found {
		if _, kept := h.devices[id]; !kept && dev.Kind == multiroom.KindAirPlay && keptCast[dev.Addr.Addr()] {
			delete(found, id)
		}
	}

	for i := range casts {
		dev, ok := h.castDevice(&casts[i])
		if ok {
			seenAt[dev.Addr.Addr()] = append(seenAt[dev.Addr.Addr()], dev.ID)
		}

		if _, kept := h.devices[dev.ID]; ok && (kept || !airplay[dev.Addr.Addr()]) {
			h.put(found, &dev)
		}
	}
}

// search is one search for serviceType, bounded by scanTimeout.
func (h *Hub) search(ctx context.Context, serviceType string) ([]mdns.Instance, error) {
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()

	return h.deps.Scan(ctx, serviceType)
}

// scanDue reports whether a search has to start now, and then counts it as started: the
// list is open, or, while the mix flows, an output that is on is not where it was (AirPlay
// or Cast). While nothing plays nothing calls it, so nothing searches for it either: a
// search every 10 s for as long as the output stays away would go on through every night.
// The searches for one that stays away come less and less often, up to searchMost apart;
// the next time the speaker plays they start again at scanEvery. The caller holds mu.
func (h *Hub) scanDue(now time.Time, flowing bool) bool {
	if h.deps.Scan == nil || h.scanning {
		return false
	}

	wanted, pause, away := now.Before(h.lease) || h.check || flowing && h.unsearched(), scanEvery, flowing && h.away()
	if !wanted {
		if !away {
			h.searches = 0

			return false
		}

		pause = min(scanEvery<<min(h.searches, maxDoublings), searchMost)
	}

	if now.Before(h.scanned.Add(pause)) {
		return false
	}

	if !wanted {
		h.searches++
	}

	h.scanning = true

	return true
}

// unsearched reports whether an AirPlay output is on that no search found since the start.
// The file may say the other AirPlay than its receiver takes, and the search before the
// first call may have failed or found nothing, for example while the Wi-Fi came up after a
// power cut: one is then made each round while the mix flows. One that cannot be reached
// is searched for less and less often (away). The caller holds mu.
func (h *Hub) unsearched() bool {
	for _, dev := range h.devices {
		if dev.On && dev.Kind == multiroom.KindAirPlay && !dev.searched && dev.state != StateUnreachable {
			return true
		}
	}

	return false
}

// away reports whether an AirPlay or Cast output that is on cannot be reached. mDNS cannot
// find a Bluetooth device: one out of range is called again instead. The caller holds mu.
func (h *Hub) away() bool {
	for _, dev := range h.devices {
		if dev.On && dev.state == StateUnreachable && dev.Kind != multiroom.KindBluetooth {
			return true
		}
	}

	return false
}

// scan searches once and takes what it finds as the list of outputs that are there. A
// device that is a Cast device and an AirPlay receiver at once is listed once, as the
// AirPlay receiver, which plays in time; one already kept as a Cast device stays one.
func (h *Hub) scan(ctx context.Context) {
	receivers, err := h.search(ctx, raopService)
	casts, castErr := h.search(ctx, castService)

	h.mu.Lock()
	defer h.mu.Unlock()

	h.scanning, h.scanned, h.check = false, h.deps.Now(), false
	defer h.look() // an output that waited for this search is called now

	found := make(map[string]Device, len(receivers)+len(casts))
	airplay := map[netip.Addr]bool{}
	seenAt := map[netip.Addr][]string{}

	for i := range receivers {
		if dev, ok := h.receiver(&receivers[i]); ok {
			h.put(found, &dev)
			airplay[dev.Addr.Addr()] = true
			seenAt[dev.Addr.Addr()] = append(seenAt[dev.Addr.Addr()], dev.ID)
		}
	}

	if err != nil {
		// The last list stands: one failed search does not make every output gone.
		h.deps.Log.Debug("outputs search failed", "err", err)

		return
	}

	if castErr != nil {
		// Only the Cast search failed: the Cast devices of the last list stand.
		h.deps.Log.Debug("cast search failed", "err", castErr)

		for id, dev := range h.found {
			if dev.Kind == multiroom.KindCast {
				found[id] = dev
				seenAt[dev.Addr.Addr()] = append(seenAt[dev.Addr.Addr()], id)
			}
		}
	}

	h.addCasts(found, airplay, seenAt, casts)

	for output, dev := range h.devices {
		seen, ok := found[output]
		if !ok {
			continue
		}

		if _, before := h.found[output]; !before && dev.misses > 0 {
			// Back on the network after it left it: called at once, not after the pause
			// that grew while it was away.
			dev.retry, dev.misses = time.Time{}, 0
		}

		dev.searched = true
		h.follow(dev, &seen)
	}

	h.found, h.seenAt = found, seenAt
	h.stopTakenSessions()
}

// stopTakenSessions counts for each output the searches in a row that found its address
// taken, and stops a session after two: one search may miss the record of a device that is
// there, such as a Cast speaker group at the address of the device that leads it. One that
// has no session is not called while its address is taken (waits). The caller holds mu.
func (h *Hub) stopTakenSessions() {
	for output, dev := range h.devices {
		if !h.taken(output, dev) {
			dev.takenScans = 0

			continue
		}

		dev.takenScans++
		if dev.session != nil && dev.takenScans >= 2 {
			h.stopTaken(output, dev)
		}
	}
}

// taken reports whether the last search found another device at the kept output dev's
// address and not dev there: a router that restarted handed that address to the other
// device, which would play what is meant for this one (a TV that turns itself on). Every id
// found there counts, also one found leaves out, such as a TV that is an AirPlay receiver
// and a Cast device at a kept Cast device's address. Nothing at its address is no sign: a
// device asleep may announce nothing. The caller holds mu.
func (h *Hub) taken(output string, dev *device) bool {
	if dev.Kind == multiroom.KindBluetooth || !dev.Addr.IsValid() {
		return false
	}

	ids := h.seenAt[dev.Addr.Addr()]

	return len(ids) > 0 && !slices.Contains(ids, output)
}

// put adds dev to found. Of two that announce one id, the one at the kept output's address
// stays, on whatever port: another may be anybody on the network. The caller holds mu.
func (h *Hub) put(found map[string]Device, dev *Device) {
	if kept, ok := h.devices[dev.ID]; ok && kept.Addr.IsValid() && found[dev.ID].Addr.Addr() == kept.Addr.Addr() {
		return
	}

	found[dev.ID] = *dev
}

// follow takes in where a search found the kept output dev. At its address it takes the
// port, the name and the encryption it announces: a Cast speaker group takes a new port
// when the device that leads it restarts or hosts the group again. At another address it
// is not followed: anybody on the network can announce its id, and that must not take the
// sound elsewhere unseen. It is switched off and marked moved, until the user switches it
// on there. The caller holds mu.
func (h *Hub) follow(dev *device, seen *Device) {
	if !dev.Addr.IsValid() || seen.Addr.Addr() == dev.Addr.Addr() && seen.Addr != dev.Addr {
		dev.Addr, h.dirty = seen.Addr, true    // never found before, or only its port moved
		dev.retry, dev.misses = time.Time{}, 0 // a dial that failed at the old port tries the new one
	}

	if seen.Addr != dev.Addr {
		if dev.moved != seen.Addr || dev.state != StateMoved {
			release(dev)

			dev.On, dev.moved, dev.state, dev.retry = false, seen.Addr, StateMoved, time.Time{}
			h.deps.Log.Info("output found at another address", "id", dev.ID)
			h.changed()
		}

		return
	}

	if dev.moved.IsValid() {
		// Back where it was switched on.
		dev.moved, dev.state = netip.AddrPort{}, ""
		h.dirty = true
	}

	if seen.AuthSetup != dev.AuthSetup || seen.AirPlay2 != dev.AirPlay2 {
		dev.retake()
	}

	if seen.Name != dev.Name || seen.AuthSetup != dev.AuthSetup || seen.AirPlay2 != dev.AirPlay2 {
		dev.Name, dev.AuthSetup, dev.AirPlay2 = seen.Name, seen.AuthSetup, seen.AirPlay2
		h.dirty = true
	}
}

// retake has dev called again, as its receiver takes another AirPlay than it was called
// with: an AirPlay 2-only receiver takes a classic session and stays silent. The caller
// holds the hub's mu.
func (dev *device) retake() {
	dev.redial = dev.dialing
	dev.retry, dev.misses = time.Time{}, 0

	if dev.session != nil {
		release(dev)

		dev.state = StateIdle
	}
}
