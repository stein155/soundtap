// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package outputs

import (
	"context"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/multiroom"
)

// ServiceType is what a classic AirPlay receiver announces itself as, named
// "<MAC>@<name>".
const ServiceType = "_raop._tcp"

const (
	idPrefix = "airplay-"
	// soundTapModel is the model a SoundTap speaker's own AirPlay receiver announces
	// (home_model in os/overlay/etc/shairport-sync.conf). A speaker plays along as a
	// speaker, not as an output of another one.
	soundTapModel = "AirPlaySpeaker1,1"
	// The encryption types of the et record this sender can do: none, and none after the
	// auth-setup step.
	encryptionNone = "0"
	encryptionMFi  = "4"
	nameMax        = 64
	// scanEvery is the pause between two searches; scanTimeout bounds one.
	scanEvery   = 10 * time.Second
	scanTimeout = 10 * time.Second
)

var (
	idRE  = regexp.MustCompile(`^airplay-[0-9a-f]{12}$`)
	macRE = regexp.MustCompile(`^[0-9A-Fa-f]{12}$`)
)

// home reports whether addr can be a device in the home: an IPv4 address of a private or
// link-local network. Anybody on the network can announce a name with any address; the
// speaker does not open a connection to the internet or to itself on the word of one.
func home(addr netip.AddrPort) bool {
	ip := addr.Addr()

	return addr.IsValid() && addr.Port() != 0 && ip.Is4() && (ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// cleanName is name as a row shows it: printable, and of a row's length.
func cleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}

		return r
	}, name))

	if runes := []rune(name); len(runes) > nameMax {
		name = string(runes[:nameMax])
	}

	return name
}

// receiver is the output behind one announced instance, and whether it is one this
// speaker can play on: not a SoundTap speaker, and open without a password or a key.
func (h *Hub) receiver(inst *mdns.Instance) (Device, bool) {
	mac, name, named := strings.Cut(inst.Name, "@")
	name = cleanName(name)

	if !named || name == "" || !macRE.MatchString(mac) || !home(inst.Addr) {
		return Device{}, false
	}

	if inst.TXT["am"] == soundTapModel || (h.deps.Ours != nil && h.deps.Ours(inst.Addr.Addr())) {
		return Device{}, false
	}

	types := strings.Split(inst.TXT["et"], ",")
	if !slices.Contains(types, encryptionNone) || strings.EqualFold(inst.TXT["pw"], "true") {
		return Device{}, false
	}

	return Device{
		ID: idPrefix + strings.ToLower(mac), Kind: multiroom.KindAirPlay, Name: name, Addr: inst.Addr,
		AuthSetup: slices.Contains(types, encryptionMFi), Percent: defaultPercent,
	}, true
}

// scanDue reports whether a search has to start now, and then counts it as started: the
// list is open, or an output that is on is not where it was. The caller holds mu.
func (h *Hub) scanDue(now time.Time) bool {
	if h.deps.Scan == nil || h.scanning || now.Before(h.scanned.Add(scanEvery)) {
		return false
	}

	wanted := now.Before(h.lease)

	for _, dev := range h.devices {
		wanted = wanted || dev.On && dev.state == StateUnreachable
	}

	h.scanning = wanted

	return wanted
}

// scan searches once and takes what it finds as the list of outputs that are there.
func (h *Hub) scan(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()

	instances, err := h.deps.Scan(ctx)
	found := make(map[string]Device, len(instances))

	for i := range instances {
		if dev, ok := h.receiver(&instances[i]); ok {
			found[dev.ID] = dev
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.scanning, h.scanned = false, h.deps.Now()

	if err != nil {
		// The last list stands: one failed search does not make every output gone.
		h.deps.Log.Debug("outputs search failed", "err", err)

		return
	}

	h.found = found

	for id, dev := range h.devices {
		seen, ok := found[id]
		if !ok || (seen.Addr == dev.Addr && seen.Name == dev.Name && seen.AuthSetup == dev.AuthSetup) {
			continue
		}

		dev.Addr, dev.Name, dev.AuthSetup = seen.Addr, seen.Name, seen.AuthSetup
		dev.retry = time.Time{}
		h.dirty = true
	}
}
