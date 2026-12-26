// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// quiet is the logger these tests hand a bare Server. web.New always sets one; nothing
// here goes through it.
func quiet() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

// proxyTo builds a Server that knows one peer, backed by a test server standing in for
// that speaker's own soundtapd.
func proxyTo(t *testing.T, peer http.Handler) (*Server, string) {
	t.Helper()

	backend := httptest.NewServer(peer)
	t.Cleanup(backend.Close)

	host, port, ok := strings.Cut(strings.TrimPrefix(backend.URL, "http://"), ":")
	if !ok {
		t.Fatalf("unexpected test server URL %q", backend.URL)
	}

	srv := testServer()

	srv.log = quiet()
	srv.SetDevice(Device{
		ID:           "SN-keuken",
		Name:         "Keuken",
		IP:           host,
		Port:         atoiPort(t, port),
		Model:        "",
		Firmware:     "",
		Departure:    false,
		Capabilities: nil,
	})
	srv.devices.by["SN-keuken"].verified = backend.URL // TestProxyForwardsOnlyToTheAnnouncedSpeaker checks the check

	return srv, "SN-keuken"
}

// An mDNS entry may name any private address. The proxy forwards there only once that
// address answered /api/info as the announced speaker, so a LAN host cannot aim it at a
// router's admin pages.
func TestProxyForwardsOnlyToTheAnnouncedSpeaker(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		answer string
		want   int
	}{
		{`{"id":"SN-keuken"}`, http.StatusOK},
		{`{"id":"SN-other"}`, http.StatusNotFound},
		{`<html>router login</html>`, http.StatusNotFound},
	} {
		var hits int

		srv, deviceID := proxyTo(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/info" {
				_, _ = io.WriteString(w, testCase.answer)

				return
			}

			hits++
		}))
		srv.devices.by[deviceID].verified = ""

		rec := proxyRequest(t, srv, "GET", "/api/devices/"+deviceID+"/api/volume")
		if rec.Code != testCase.want {
			t.Errorf("peer answering %s: status %d, want %d", testCase.answer, rec.Code, testCase.want)
		}

		if wantHits := map[bool]int{true: 1, false: 0}[testCase.want == http.StatusOK]; hits != wantHits {
			t.Errorf("peer answering %s: %d forwarded requests, want %d", testCase.answer, hits, wantHits)
		}
	}
}

// Two speakers that swap addresses (a router that restarted) leave the proxy's check of the
// old address behind. Another speaker announced there, or a probe that finds the speaker
// gone from it, makes the proxy ask /api/info again, so the request is not forwarded to
// the speaker that took the address.
func TestProxyChecksAnAddressAgainAfterASwap(t *testing.T) {
	t.Parallel()

	for name, swap := range map[string]func(*Server, Device){
		"another speaker announced": func(srv *Server, keuken Device) {
			zolder := keuken
			zolder.ID, zolder.Name = "SN-zolder", "Zolder"
			srv.SetDevice(zolder)
		},
		"a probe found it gone": func(srv *Server, _ Device) {
			srv.peerGone = func(Device) bool { return true }
			srv.probePeers(t.Context())
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var hits atomic.Int32

			answer := atomic.Value{}
			answer.Store(`{"id":"SN-keuken"}`)

			srv, deviceID := proxyTo(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/info" {
					_, _ = io.WriteString(w, answer.Load().(string))

					return
				}

				hits.Add(1)
			}))

			keuken := srv.devices.by[deviceID].device

			answer.Store(`{"id":"SN-zolder"}`)
			swap(srv, keuken)

			rec := proxyRequest(t, srv, "GET", "/api/devices/"+deviceID+"/api/volume")
			if rec.Code == http.StatusOK || hits.Load() != 0 {
				t.Fatalf("status %d, %d requests forwarded to the speaker that took the address", rec.Code, hits.Load())
			}
		})
	}
}

func atoiPort(t *testing.T, port string) uint16 {
	t.Helper()

	var peerPort uint16

	for _, c := range port {
		if c < '0' || c > '9' {
			t.Fatalf("bad port %q", port)
		}

		peerPort = peerPort*10 + uint16(c-'0')
	}

	return peerPort
}

func proxyRequest(t *testing.T, srv *Server, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	req.SetPathValue("id", pathID(target))
	req.SetPathValue("rest", pathRest(target))

	rec := httptest.NewRecorder()
	srv.deviceProxy(rec, req)

	return rec
}

// The mux fills these in production; the handler is exercised directly here so the test
// does not depend on the rest of the routing table.
func pathID(target string) string {
	rest := strings.TrimPrefix(target, "/api/devices/")
	id, _, _ := strings.Cut(rest, "/")

	return id
}

func pathRest(target string) string {
	rest := strings.TrimPrefix(target, "/api/devices/")

	_, after, _ := strings.Cut(rest, "/")
	if q := strings.IndexByte(after, '?'); q >= 0 {
		after = after[:q]
	}

	return after
}

func TestProxyReachesThePeersOwnAPI(t *testing.T) {
	t.Parallel()

	var gotPath, gotQuery, gotOrigin string

	s, id := proxyTo(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotOrigin = r.URL.Path, r.URL.RawQuery, r.Header.Get("Origin")
		_, _ = io.WriteString(w, `{"volume":42}`)
	}))

	rec := proxyRequest(t, s, "GET", "/api/devices/"+id+"/api/volume?x=1")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}

	if gotPath != "/api/volume" {
		t.Fatalf("peer saw path %q, want /api/volume", gotPath)
	}

	if gotQuery != "x=1" {
		t.Fatalf("peer saw query %q, want x=1", gotQuery)
	}
	// The peer runs the same host and CSRF guard we do. Forwarding our Origin would make
	// every proxied write look cross-origin to it.
	if gotOrigin != "" {
		t.Fatalf("peer saw Origin %q, want it stripped", gotOrigin)
	}

	if rec.Body.String() != `{"volume":42}` {
		t.Fatalf("body %q", rec.Body.String())
	}
}

// The registry is filled from unauthenticated multicast. A proxy that will fetch any path
// from any address in it is an open relay for anything that can get an entry in.
func TestProxyForwardsOnlyAPIPaths(t *testing.T) {
	t.Parallel()

	s, id := proxyTo(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("peer was reached for a non-API path")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	for _, path := range []string{"../etc/passwd", "api/../etc/passwd", "api/./x/../../y", "volume/../../y"} {
		rec := proxyRequest(t, s, "GET", "/api/devices/"+id+"/"+path)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status %d, want 403", path, rec.Code)
		}
	}
}

// The reference writes a speaker's routes short, /api/devices/{device}/volume; the UI sends the
// older /api/devices/{id}/api/volume. Both reach the same route, and never one outside /api/.
func TestProxyTakesShortAndLongPaths(t *testing.T) {
	t.Parallel()

	var got string

	srv, deviceID := proxyTo(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.Path }))

	for path, want := range map[string]string{
		"volume":            "/api/volume",
		"api/volume":        "/api/volume",
		"presets/3":         "/api/presets/3",
		"index.html":        "/api/index.html",
		"apifoo/bar":        "/api/apifoo/bar",
		"update":            coreUpdatePath,
		"api/core-update":   coreUpdatePath,
		"spotify/me/recent": "/api/spotify/me/recent",
	} {
		got = ""

		rec := proxyRequest(t, srv, "GET", "/api/devices/"+deviceID+"/"+path)
		if rec.Code != http.StatusOK || got != want {
			t.Errorf("%s: status %d, peer saw %q, want %q", path, rec.Code, got, want)
		}

		// What guards a proxied request judges the route the proxy forwards to.
		if route := routePath("/api/devices/" + deviceID + "/" + path); route != want {
			t.Errorf("routePath of %s = %q, want %q", path, route, want)
		}
	}
}

func TestProxyToAnUnknownDeviceIs404(t *testing.T) {
	t.Parallel()

	s, _ := proxyTo(t, http.NotFoundHandler())

	rec := proxyRequest(t, s, "GET", "/api/devices/SN-nobody/api/info")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

// A speaker that is unplugged, rebooting or re-flashing is the normal case, not a 500:
// the UI has to be able to say "offline" and keep working.
func TestProxyToAnUnreachablePeerIs502(t *testing.T) {
	t.Parallel()

	srv := testServer()

	srv.log = quiet()
	srv.SetDevice(Device{
		ID:           "SN-gone",
		Name:         "Zolder",
		IP:           "127.0.0.1",
		Port:         9,
		Model:        "",
		Firmware:     "",
		Departure:    false,
		Capabilities: nil,
	})

	rec := proxyRequest(t, srv, "GET", "/api/devices/SN-gone/api/info")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status %d, want 502: %s", rec.Code, rec.Body.String())
	}
}

func TestProxyToItselfIsServedHere(t *testing.T) {
	t.Parallel()

	srv := testServer()

	srv.log = quiet()
	srv.ReconfigureForTest(func(o *Options) { o.Speaker.Serial = "SN-self" })

	var got string

	srv.local = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.Path

		w.WriteHeader(http.StatusTeapot)
	})

	for _, path := range []string{"api/play/1", "play/1"} {
		got = ""

		rec := proxyRequest(t, srv, "POST", "/api/devices/SN-self/"+path)
		if rec.Code != http.StatusTeapot || got != "POST /api/play/1" {
			t.Fatalf("%s: status %d, local saw %q; want the local route table to serve POST /api/play/1",
				path, rec.Code, got)
		}
	}
}

// A peer comes from unauthenticated multicast and can answer text/html; opened through
// this speaker, that page must not run on this speaker's origin.
func TestProxySandboxesThePeersAnswer(t *testing.T) {
	t.Parallel()

	s, id := proxyTo(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<script>fetch("/api/power")</script>`)
	}))

	rec := proxyRequest(t, s, "GET", "/api/devices/"+id+"/api/x")
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("Content-Security-Policy = %q, want a sandbox", csp)
	}
}

// Anyone on the LAN can advertise a peer over mDNS; only a private address may become one,
// or the proxy would relay the browser's requests to any host on the internet.
func TestPeersArePrivateAddressesOnly(t *testing.T) {
	t.Parallel()

	for addr, want := range map[string]bool{
		"192.168.1.5": true, "10.0.0.2": true, "172.16.4.1": true, "fd00::5": true,
		"198.51.100.10": false, "8.8.8.8": false, "100.64.0.1": false, "2001:db8::1": false,
		"127.0.0.1": false, "169.254.1.1": false, "224.0.0.251": false, "0.0.0.0": false,
	} {
		if got := privatePeerIP(net.ParseIP(addr)); got != want {
			t.Errorf("%s allowed = %v, want %v", addr, got, want)
		}
	}

	srv := testServer()

	srv.log = quiet()
	srv.SetDevice(Device{
		ID:           "SN-far",
		Name:         "Far",
		IP:           "198.51.100.10",
		Port:         80,
		Model:        "",
		Firmware:     "",
		Departure:    false,
		Capabilities: nil,
	})

	if rec := proxyRequest(t, srv, "GET", "/api/devices/SN-far/api/info"); rec.Code != http.StatusNotFound {
		t.Fatalf("public peer registered: %d", rec.Code)
	}
}

// A peer's redirect stays on the peer, and nowhere else.
func TestPeerLocation(t *testing.T) {
	t.Parallel()

	for loc, want := range map[string]string{
		"/?setup=wifi":                    "/api/devices/SN-peer/?setup=wifi",
		"http://192.168.1.9:80/api/x?a=1": "/api/devices/SN-peer/api/x?a=1",
		"next":                            "next",
		"http://evil.example/":            "",
		"//evil.example/x":                "",
		"https://192.168.1.9:80/":         "",
		"javascript:alert(1)":             "",
		// Browsers read a backslash as a slash, so these leave for another host.
		`\\evil.example/x`: "",
		`\/evil.example/x`: "",
		`/\evil.example/x`: "",
		// So would a tab, which browsers drop, and a backslash ending the host.
		"/\t/evil.example/x":                   "",
		`http://evil.example\@192.168.1.9:80/`: "",
	} {
		if got := peerLocation(loc, "SN-peer", "192.168.1.9:80"); got != want {
			t.Errorf("peerLocation(%q) = %q, want %q", loc, got, want)
		}
	}
}
