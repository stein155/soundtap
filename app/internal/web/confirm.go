// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/web/apierror"
	"github.com/stein155/soundtap/app/internal/wifi"
)

// ConfirmWindow is how long a dangerous request waits for a key held on the speaker.
const ConfirmWindow = 60 * time.Second

// DeviceTokenHeader carries the one-time token from /run/soundtap/confirm-token. Whoever
// can read that file has root on the speaker already, so it stands in for the hold on the
// speaker: the bench scripts read it over ssh.
const DeviceTokenHeader = "X-SoundTap-Device-Token" //nolint:gosec // a header name, not a credential

// ErrNotConfirmed is what a DeviceConfirm returns when nobody held a key in time.
var ErrNotConfirmed = errors.New("not confirmed on the speaker")

// ErrConfirmSuperseded is what a waiting request gets when a newer one takes its place:
// one request waits for the hold at a time, and the newest wins.
var ErrConfirmSuperseded = errors.New("a newer request waits for the button instead")

// DeviceConfirm blocks until a key on the speaker is held, the token matches, a newer
// request replaces this one, the window closes or ctx ends. what is the request's method
// and path: the log and the ST20 panel name the action by it.
type DeviceConfirm func(ctx context.Context, what, token string) error

// needsPress reports whether a request changes what runs on the speaker, wipes it, takes
// it off the network or reads its memory: those need a key held on the speaker itself.
// Everything else, the peer routes among them, stays open on the home network. Every install
// upload needs the press, signed or not (ADR 0048): a release's .sig can be sent with any
// body, and the install writes the fallback slot before it can compare the digest.
func needsPress(r *http.Request) bool {
	path := r.URL.Path
	switch r.Method {
	case http.MethodGet, http.MethodHead: // the mux serves HEAD on a GET pattern
		return path == "/api/debug"
	case http.MethodPost:
		switch path {
		// POST /api/update is not here: the speaker fetches the release itself and
		// installs it only when its .sig verifies (ADR 0048).
		// Clearing Bluetooth pairings, or forgetting one, is here too: anyone on the LAN
		// could otherwise unpair the owner's phone again and again, and pairing again needs
		// the speaker. Turning crash reports on opens a view of the logs and traces to the
		// home network, which the support bundle keeps behind the press.
		case "/api/factory-reset", "/api/restore", "/api/reboot", wifiPath, "/api/setup",
			"/api/bluetooth/clear", bluetoothForgetPath, crashReportsOnPath, pairPath, trialBackPath:
			return true
		case firmwareUploadPath:
			// Without ?install=1 it only says what a package is.
			return r.URL.Query().Get("install") == "1"
		}
	case http.MethodDelete:
		return strings.HasPrefix(path, pairPath+"/")
	default:
		// Anything else needs nothing here.
	}

	return false
}

// pressesInHandler reports whether a press route asks for the press from its own handler,
// once it has checked what it was asked: forgetting one Bluetooth device checks that the
// address is paired first, so a stale list does not send the owner to the speaker for a 404,
// and going back from an untested model that there is a trial to leave.
func pressesInHandler(r *http.Request) bool {
	return r.Method == http.MethodPost && (r.URL.Path == bluetoothForgetPath || r.URL.Path == trialBackPath)
}

// bluetoothForgetPath forgets one paired Bluetooth device.
const bluetoothForgetPath = "/api/bluetooth/forget"

// wifiPath joins the speaker to a Wi-Fi network.
const wifiPath = "/api/wifi"

// setupAPMarkerFile is the setup AP's marker, a system path (sysPath): the Wi-Fi manager
// keeps it while the AP is up, with wifi.SetupAPForSetup in it when the AP is up for setup
// rather than only for the saved network's next try.
const setupAPMarkerFile = "/run/soundtap/setup-ap"

// setupAPIface is the setup AP's interface, as the Wi-Fi manager and the firewall name it.
const setupAPIface = "wlan1"

// eth0CarrierFile says 1 while the cable has a link, a system path (sysPath).
const eth0CarrierFile = "/sys/class/net/eth0/carrier"

// setupAPPrefixLen is the length of the setup AP's subnet, 192.168.42.0/24 (ADR 0063).
const setupAPPrefixLen = 24

// setupAPNet is the setup AP's address in its subnet.
func setupAPNet() netip.Prefix {
	return netip.PrefixFrom(netip.MustParseAddr(wifi.APAddress), setupAPPrefixLen)
}

// setupAPJoin reports whether r joins the speaker to a Wi-Fi network from a phone on the
// setup AP while that AP is up for setup (wifi.SetupAPForSetup): no network is saved, or
// someone asked for the AP at the speaker. That join needs no hold, as on stock (ADR 0144).
// The AP that only waits for the saved network's retry keeps the hold: it opens by itself
// during an outage, with nobody at the speaker. So does a speaker on the LAN beside its AP
// (setupAPOnlyLink). The proof is the connection's own addresses, not a header the phone
// sends: it arrived on the AP's address from the AP's subnet. The speaker's replies to that
// subnet go out of the AP's interface, so a host elsewhere that sends from such an address
// never completes the connection. When the AP goes down its marker and its address go with
// it, and so does the exemption.
func (s *Server) setupAPJoin(r *http.Request) bool {
	if r.Method != http.MethodPost || r.URL.Path != wifiPath || !fromSetupAPSubnet(r) {
		return false
	}

	marker, err := os.ReadFile(sysPath(s.sysRoot, setupAPMarkerFile))
	if err != nil || string(marker) != wifi.SetupAPForSetup || s.cablePlugged() || !s.setupAPOnlyLink() {
		return false
	}

	s.log.Info("Wi-Fi join from a phone on the setup AP; no hold needed", "from", r.RemoteAddr)

	return true
}

// cablePlugged reports whether eth0 has a link: a cabled ST20 or ST300 is on the LAN before
// its lease and while its router restarts too, with no address to show for it.
func (s *Server) cablePlugged() bool {
	carrier, err := os.ReadFile(sysPath(s.sysRoot, eth0CarrierFile))

	return err == nil && strings.TrimSpace(string(carrier)) == "1"
}

// fromSetupAPSubnet reports whether r arrived on the setup AP's address from another address
// in its subnet: the speaker itself, calling its own AP address, is no phone on the AP.
func fromSetupAPSubnet(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok || local == nil {
		return false
	}

	localAddr, err := netip.ParseAddrPort(local.String())
	if err != nil || localAddr.Addr().Unmap() != setupAPNet().Addr() {
		return false
	}

	remote, err := netip.ParseAddrPort(r.RemoteAddr)

	from := remote.Addr().Unmap()

	return err == nil && setupAPNet().Contains(from) && from != setupAPNet().Addr()
}

// setupAPOnlyLink reports whether the setup AP is up and is the speaker's only network: the
// AP's interface holds the AP's address; no other interface has an address in the AP's
// subnet, as a network numbered like the AP would otherwise reach the AP's address with a
// source in it; and neither the cable nor the Wi-Fi station has an address beyond link-local.
// An ST20 or ST300 with no Wi-Fi saved runs the AP beside its cable, and is on the LAN then.
func (s *Server) setupAPOnlyLink() bool {
	list := s.ifaceAddrs
	if list == nil {
		list = interfaceAddrs
	}

	byIface, err := list()
	if err != nil {
		return false
	}

	apUp := false

	for name, addrs := range byIface {
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}

			ip, _ := netip.AddrFromSlice(ipnet.IP)
			ones, _ := ipnet.Mask.Size()
			prefix := netip.PrefixFrom(ip.Unmap(), ones)

			switch {
			case !prefix.IsValid():
				return false // an address it cannot place: no exemption
			case name == setupAPIface && prefix.Addr() == setupAPNet().Addr():
				apUp = true
			case prefix.Overlaps(setupAPNet()):
				return false // the AP's subnet on another link too
			case OnLAN(name, prefix.Addr()):
				return false // on the LAN as well
			default:
				// Another link's address outside the AP's subnet: loopback, link-local.
			}
		}
	}

	return apUp
}

// OnLAN reports whether addr on the interface named iface puts the speaker on the LAN: the
// cable or the Wi-Fi station, with an address beyond loopback and link-local. The setup
// AP's interface never counts.
func OnLAN(iface string, addr netip.Addr) bool {
	return (iface == "eth0" || iface == "wlan0") && addr.IsGlobalUnicast()
}

// interfaceAddrs lists every network interface's addresses.
func interfaceAddrs() (map[string][]net.Addr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("interfaces: %w", err)
	}

	byIface := make(map[string][]net.Addr, len(ifaces))

	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			return nil, fmt.Errorf("%s addresses: %w", iface.Name, err)
		}

		byIface[iface.Name] = addrs
	}

	return byIface, nil
}

// onDevice holds a dangerous request until someone holds a key on the speaker. An install
// upload waits for it whether or not it carries a .sig (ADR 0048). A route that asks for
// the press itself (pressesInHandler) passes through, and so does a Wi-Fi join from a phone
// on the setup AP while it is up for setup (setupAPJoin).
func (s *Server) onDevice(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !needsPress(r) || pressesInHandler(r) || s.setupAPJoin(r) || s.pressed(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}

// pressed waits for the hold on the speaker; on false it has written the error. A paired
// client's token passes at once. Any other token, a wrong one included, waits for the hold
// like no token at all, so a guess learns nothing until the window closes.
func (s *Server) pressed(w http.ResponseWriter, r *http.Request) bool {
	if s.deviceConfirm == nil {
		return true
	}

	if id := s.pairs.match(r.Header.Get(ClientTokenHeader), time.Now().UTC()); id != "" {
		s.log.Info("confirmed by paired client", "id", id, "action", r.Method+" "+r.URL.Path)

		return true
	}

	switch err := s.deviceConfirm(r.Context(), r.Method+" "+r.URL.Path, r.Header.Get(DeviceTokenHeader)); {
	case err == nil:
		return true
	case errors.Is(err, ErrConfirmSuperseded):
		apiErrorCode(w, http.StatusConflict, apierror.ConfirmSuperseded, err.Error())
	case errors.Is(err, ErrNotConfirmed):
		apiErrorCode(w, http.StatusForbidden, apierror.NotConfirmed, "hold a button on the speaker to confirm")
	default:
		// The caller went away while the speaker waited.
		apiError(w, http.StatusRequestTimeout, err.Error())
	}

	return false
}
