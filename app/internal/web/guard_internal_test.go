// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testNames are the .local names mDNS publishes for the speaker under test.
func testNames() []string { return []string{"keuken.local", "soundtap.local"} }

type fakeMDNS struct{}

func (fakeMDNS) Hostname() string   { return "keuken.local" }
func (fakeMDNS) SharedName() string { return "soundtap.local" }
func (fakeMDNS) SetName(string)     {}

func TestHostAllowed(t *testing.T) {
	t.Parallel()

	cases := []struct {
		host string
		want bool
	}{
		{"192.168.1.42:8080", true},
		{"192.168.1.42", true},
		{"127.0.0.1:8000", true},
		{"[::1]:8080", true},
		{"[2001:db8::1]", true},        // an IPv6 literal without a port
		{"[fe80::1%25wlan0]:80", true}, // a literal with a zone: no name to rebind either
		{"localhost:8080", true},
		{"keuken.local", true},
		{"keuken.local:8080", true},
		{"keuken.local.:8080", true}, // trailing dot
		{"Keuken.LOCAL", true},       // names are case-insensitive
		{"soundtap.local", true},     // the shared name
		{"evil.local", false},        // a .local the attacker answers mDNS for
		{"evil.local:8080", false},
		{"evil.com:8080", false}, // rebinding target
		{"attacker.example", false},
		{"", false},
	}
	for _, c := range cases {
		if got := hostAllowed(c.host, testNames()); got != c.want {
			t.Errorf("hostAllowed(%q) = %v, want %v", c.host, got, c.want)
		}
	}
}

func TestGuardBlocksRebindingAndCSRF(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := testServer()
	handler := srv.Guard(ok)

	req := func(method, host, origin, secFetch string) int {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://x/api/settings", http.NoBody)

		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}

		if secFetch != "" {
			r.Header.Set("Sec-Fetch-Site", secFetch)
		}

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		return w.Code
	}

	// GET from the speaker's own address passes.
	if code := req("GET", "192.168.1.42:8080", "", ""); code != http.StatusOK {
		t.Errorf("GET same-host = %d, want 200", code)
	}
	// No other site may frame the UI (clickjacking).
	rec := httptest.NewRecorder()
	handler.ServeHTTP(
		rec,
		httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://192.168.1.42/", nil),
	)

	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q, want DENY", got)
	}
	// DNS rebinding: request arrives under the attacker's hostname.
	if code := req("GET", "evil.com", "", ""); code != http.StatusForbidden {
		t.Errorf("GET rebinding host = %d, want 403", code)
	}
	// Rebinding under a .local the attacker answers mDNS for, with or without mDNS up.
	if code := req("PUT", "evil.local", "http://evil.local", ""); code != http.StatusForbidden {
		t.Errorf("PUT foreign .local, no mDNS = %d, want 403", code)
	}

	srv.SetMDNS(fakeMDNS{})

	if code := req("PUT", "evil.local", "http://evil.local", ""); code != http.StatusForbidden {
		t.Errorf("PUT foreign .local = %d, want 403", code)
	}

	if code := req("PUT", "keuken.local", "http://keuken.local", ""); code != http.StatusOK {
		t.Errorf("PUT own .local = %d, want 200", code)
	}
	// CSRF: cross-origin mutating request is refused (Origin mismatch).
	if code := req("PUT", "192.168.1.42:8080", "http://evil.com", ""); code != http.StatusForbidden {
		t.Errorf("PUT cross-origin = %d, want 403", code)
	}
	// Same-origin mutating request passes.
	if code := req("PUT", "192.168.1.42:8080", "http://192.168.1.42:8080", ""); code != http.StatusOK {
		t.Errorf("PUT same-origin = %d, want 200", code)
	}
	// Simple POST with no Origin but a cross-site Sec-Fetch-Site is refused.
	if code := req("POST", "192.168.1.42:8080", "", "cross-site"); code != http.StatusForbidden {
		t.Errorf("POST cross-site = %d, want 403", code)
	}
}

// A GET that waits for the press is refused from another site, directly and through the
// device proxy: an image tag on any page would otherwise take the press lane and supersede
// the owner's waiting request. curl, a typed address and the speaker's own page still get
// through, and an ordinary GET from another site is no business of the guard's.
func TestGuardRefusesCrossSitePressGETs(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	handler := testServer().Guard(ok)

	get := func(method, target string, headers ...string) int {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://x"+target, http.NoBody)
		r.Host = "192.168.1.42"

		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		return w.Code
	}

	for _, target := range []string{
		"/api/debug", "/api/debug?download=1", "/api/devices/abc123/api/debug", "/api/devices/abc123/debug",
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			for _, refused := range [][]string{
				{"Sec-Fetch-Site", "cross-site"},
				{"Sec-Fetch-Site", "same-site"},
				{"Origin", "http://evil.example", "Sec-Fetch-Site", "cross-site"},
				{"Origin", "http://192.168.1.43"},
			} {
				if code := get(method, target, refused...); code != http.StatusForbidden {
					t.Errorf("%s %s with %v = %d, want 403", method, target, refused, code)
				}
			}

			for _, allowed := range [][]string{
				nil,                               // curl
				{"Sec-Fetch-Site", "none"},        // a typed address or a bookmark
				{"Sec-Fetch-Site", "same-origin"}, // the speaker's own page
				{"Origin", "http://192.168.1.42:8080", "Sec-Fetch-Site", "same-site"}, // its page on another port
			} {
				if code := get(method, target, allowed...); code != http.StatusOK {
					t.Errorf("%s %s with %v = %d, want 200", method, target, allowed, code)
				}
			}
		}
	}

	if code := get(http.MethodGet, "/api/now_playing", "Sec-Fetch-Site", "cross-site"); code != http.StatusOK {
		t.Errorf("cross-site GET of an open route = %d, want 200", code)
	}
}

func TestSameSpeakerOrigin(t *testing.T) {
	t.Parallel()

	cases := []struct {
		origin, host string
		want         bool
	}{
		// Another port on the same speaker counts as the same speaker.
		{"http://192.0.2.129", "192.0.2.129:8080", true},
		{"http://192.0.2.129:80", "192.0.2.129:8080", true},
		{"http://keuken.local", "keuken.local:8080", true},
		{"http://keuken.local.", "keuken.local:8080", true},
		{"http://192.0.2.129:8080", "192.0.2.129:8080", true}, // plain same-origin
		// IPv6: brackets with or without a port, spelled differently, are the same speaker.
		{"http://[2001:db8::81]", "[2001:db8::81]:8080", true},
		{"http://[2001:DB8:0::81]", "[2001:db8::81]", true},
		{"http://[2001:db8::82]", "[2001:db8::81]:8080", false},
		// Another machine on the LAN is still cross-origin, port notwithstanding.
		{"http://192.0.2.130", "192.0.2.129:8080", false},
		{"http://keuken.local", "woonkamer.local:8080", false},
		// A foreign .local is refused even when origin and host agree.
		{"http://evil.local", "evil.local:8080", false},
		// A real domain never qualifies, which is what keeps rebinding blocked.
		{"http://evil.com", "192.0.2.129:8080", false},
		{"https://192.0.2.129", "192.0.2.129:8080", false}, // we are http-only
		{"null", "192.0.2.129:8080", false},                // sandboxed iframe
		{"", "192.0.2.129:8080", false},
	}
	for _, c := range cases {
		if got := sameSpeakerOrigin(c.origin, c.host, testNames()); got != c.want {
			t.Errorf("sameSpeakerOrigin(%q, %q) = %v, want %v", c.origin, c.host, got, c.want)
		}
	}
}

func TestGuardCORSForUIOnPort80(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := testServer()
	handler := srv.Guard(ok)

	request := func(method, origin string, acrm string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://x/api/settings", http.NoBody)

		r.Host = "192.0.2.129:8080"
		if origin != "" {
			r.Header.Set("Origin", origin)
		}

		if acrm != "" {
			r.Header.Set("Access-Control-Request-Method", acrm)
		}

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		return w
	}

	// Without the echoed header the browser discards the response, so the UI on :80
	// would render empty even though the request itself succeeded.
	res := request(http.MethodGet, "http://192.0.2.129", "")
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "http://192.0.2.129" {
		t.Errorf("GET Allow-Origin = %q, want the speaker's :80 origin", got)
	}

	if got := res.Header().Get("Vary"); got != "Origin" {
		t.Errorf("Vary = %q, want Origin", got)
	}
	// No credentialed cross-origin request exists: the API carries no cookie or auth
	// header, so advertising credential support would only widen what a same-origin
	// echo permits.
	if got := res.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Errorf("Allow-Credentials = %q, want it unset", got)
	}

	// A JSON PUT is preflighted; refusing it would break every settings change.
	res = request(http.MethodOptions, "http://192.0.2.129", http.MethodPut)
	if res.Code != http.StatusNoContent {
		t.Errorf("preflight status = %d, want 204", res.Code)
	}

	if got := res.Header().Get("Access-Control-Allow-Methods"); got == "" {
		t.Error("preflight did not advertise allowed methods")
	}

	// Same widening must not reach another host on the LAN.
	res = request(http.MethodOptions, "http://192.0.2.130", http.MethodPut)
	if res.Code != http.StatusForbidden {
		t.Errorf("foreign preflight status = %d, want 403", res.Code)
	}

	if got := request(http.MethodGet, "http://evil.com", "").Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("echoed Allow-Origin for a foreign origin: %q", got)
	}

	// The mutating path must accept the :80 UI now that it is same-speaker.
	if res = request(http.MethodPut, "http://192.0.2.129", ""); res.Code != http.StatusOK {
		t.Errorf("PUT from the :80 UI = %d, want 200", res.Code)
	}

	if res = request(http.MethodPut, "http://192.0.2.130", ""); res.Code != http.StatusForbidden {
		t.Errorf("PUT from another host = %d, want 403", res.Code)
	}
}

// TestGuardProtectsDestructiveEndpoints pins the surface that used to sit behind the
// admin password. With login-less LAN access, the guard is the only thing standing
// between a web page a user merely visits and a speaker that reflashes, factory-resets
// or repoints its Wi-Fi — so every one of these must refuse a cross-origin mutation.
func TestGuardProtectsDestructiveEndpoints(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := testServer()
	handler := srv.Guard(ok)

	paths := []string{
		"/api/update", "/api/core-update", "/api/firmware", "/api/reboot", "/api/restore",
		"/api/factory-reset", "/api/wifi", "/api/setup", "/api/backup",
		"/api/debug", "/api/settings", "/api/presets/1", "/api/presets/move",
	}
	for _, path := range paths {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
			// Cross-origin: an attacker's page driving the speaker with fetch().
			r := httptest.NewRequestWithContext(t.Context(), method, "http://x"+path, http.NoBody)
			r.Host = "192.168.1.42:8080"
			r.Header.Set("Origin", "http://evil.com")

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)

			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s cross-origin = %d, want 403", method, path, rec.Code)
			}

			// No Origin (a form post or img/iframe navigation) but a cross-site
			// Sec-Fetch-Site, which every current browser sends.
			r = httptest.NewRequestWithContext(t.Context(), method, "http://x"+path, http.NoBody)
			r.Host = "192.168.1.42:8080"
			r.Header.Set("Sec-Fetch-Site", "cross-site")

			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, r)

			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s cross-site = %d, want 403", method, path, rec.Code)
			}

			// Reached under an attacker-controlled hostname (DNS rebinding).
			r = httptest.NewRequestWithContext(t.Context(), method, "http://x"+path, http.NoBody)
			r.Host = "evil.com"
			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, r)

			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s rebinding host = %d, want 403", method, path, rec.Code)
			}
		}
	}
}

// A request held for a key press reads its body after the press. Past the server's
// buffer the rest comes off the socket then, so the read deadline has to cover the
// press window: a restore pressed after 30 s was refused as unreadable.
func TestBodyStaysReadableThroughThePressWindow(t *testing.T) {
	t.Parallel()

	const bodyReadTimeout = 50 * time.Millisecond

	body := strings.Repeat("a", 10<<10) // more than the server's 4 KB read buffer

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		boundBody(w, r, bodyReadTimeout, uploadIdleTimeout)
		time.Sleep(4 * bodyReadTimeout) // the press comes late, but inside the window

		n, err := io.Copy(io.Discard, r.Body)
		fmt.Fprintf(w, "%d %v", n, err)
	}))
	defer srv.Close()

	post := func(path string) string {
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()

		fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n", path, len(body))
		time.Sleep(bodyReadTimeout / 2) // the body after the headers, as a browser may send it

		_, _ = io.WriteString(conn, body)

		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		got, _ := io.ReadAll(resp.Body)

		return string(got)
	}
	if got, want := post("/api/restore"), fmt.Sprintf("%d <nil>", len(body)); got != want {
		t.Errorf("press route read %q, want %q", got, want)
	}
	// Every other route keeps the short bound on a slow client.
	if got := post("/api/volume"); !strings.Contains(got, "timeout") {
		t.Errorf("ordinary route read %q, want a timeout", got)
	}
}

// deadlineRecorder lets the upload test inspect deadlines without waiting on a socket.
type deadlineRecorder struct {
	http.ResponseWriter

	deadline time.Time
}

func (w *deadlineRecorder) SetReadDeadline(d time.Time) error {
	w.deadline = d

	return nil
}

// An active upload gets a fresh idle window on every read, capped by the total window.
// A stalled socket still times out through the actual HTTP server.
func TestStalledUploadEndsAfterTheIdleWindow(t *testing.T) {
	t.Parallel()

	const uploadIdleTimeout = 100 * time.Millisecond

	now := time.Unix(0, 0)
	end := now.Add(3 * uploadIdleTimeout)
	rec := &deadlineRecorder{ResponseWriter: httptest.NewRecorder(), deadline: time.Time{}}
	body := &idleBody{
		ReadCloser: io.NopCloser(strings.NewReader("abcdefg")),
		rc:         http.NewResponseController(rec),
		end:        end,
		idle:       uploadIdleTimeout,
		now:        func() time.Time { return now },
	}

	for read := range 7 {
		buf := make([]byte, 1)

		_, err := body.Read(buf)
		if err != nil {
			t.Fatal(err)
		}

		want := now.Add(uploadIdleTimeout)
		if want.After(end) {
			want = end
		}

		if !rec.deadline.Equal(want) {
			t.Fatalf("read %d deadline %v, want %v", read, rec.deadline, want)
		}

		now = now.Add(uploadIdleTimeout / 2)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		boundBody(w, r, bodyReadTimeout, uploadIdleTimeout)

		n, err := io.Copy(io.Discard, r.Body)
		fmt.Fprintf(w, "%d %v", n, err)
	}))
	defer srv.Close()

	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\na", firmwareUploadPath)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	got, err := io.ReadAll(resp.Body)
	if err != nil || !strings.Contains(string(got), "1 ") || !strings.Contains(string(got), "timeout") {
		t.Errorf("stalled upload read %q, error %v; want one byte and a timeout", got, err)
	}
}

// The names a home router gives the speaker pass; an attacker's still do not.
func TestRouterNames(t *testing.T) {
	t.Parallel()

	resolv := filepath.Join(t.TempDir(), "resolv.conf")

	err := os.WriteFile(resolv, []byte("search fritz.box home.arpa.\ndomain lan\nnameserver 192.168.1.1\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	names := append(append([]string{}, testNames()...), routerNames("keuken.local", resolv)...)
	for host, want := range map[string]bool{
		"keuken":              true,
		"keuken.fritz.box":    true,
		"KEUKEN.home.arpa:80": true,
		"keuken.lan":          true,
		"keuken.evil.com":     false,
		"evil.fritz.box":      false,
		"keukenx.fritz.box":   false,
		"fritz.box":           false,
	} {
		if got := hostAllowed(host, names); got != want {
			t.Errorf("hostAllowed(%q) = %v, want %v", host, got, want)
		}
	}

	if got := routerNames("keuken.local", filepath.Join(t.TempDir(), "none")); len(got) != 1 || got[0] != "keuken" {
		t.Errorf("without resolv.conf: %v, want only the bare name", got)
	}
}

// avahi calls the speaker soundtap-<id>.local, but the host name it gives its router in DHCP
// is its room name: the router lists it, and its DNS answers for it, as "keuken". Opened under
// that name, the speaker answers; another name still gets the wrong-host page.
func TestGuardTakesTheNameTheRouterKnows(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.SetMDNS(speakerMDNS{})
	srv.kernelHost = func() (string, error) { return "keuken", nil }
	handler := srv.Guard(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	)

	for host, want := range map[string]int{
		"keuken":                http.StatusOK,
		"KEUKEN:80":             http.StatusOK,
		"soundtap-a1b2c3.local": http.StatusOK,
		"soundtap.local":        http.StatusOK,
		"keukenx":               http.StatusForbidden,
		"keuken.evil.example":   http.StatusForbidden,
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+host+"/", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		if w.Code != want {
			t.Errorf("%s: %d, want %d", host, w.Code, want)
		}
	}
}

// speakerMDNS names the speaker as avahi does on a speaker: by its device id.
type speakerMDNS struct{ fakeMDNS }

func (speakerMDNS) Hostname() string { return "soundtap-a1b2c3.local" }

// A browser under a name the speaker does not answer to gets a page with addresses that
// work; the API keeps its JSON refusal.
func TestWrongHostPage(t *testing.T) {
	t.Parallel()

	handler := testServer().Guard(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	)
	get := func(path string) *httptest.ResponseRecorder {
		ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, &net.TCPAddr{
			IP:   net.IPv4(192, 168, 1, 42),
			Port: 80,
		})
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://evil.example"+path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		return w
	}

	page := get("/")
	if page.Code != http.StatusForbidden || !strings.Contains(page.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(page.Body.String(), "http://192.168.1.42/") {
		t.Errorf("page: %d %q %q", page.Code, page.Header().Get("Content-Type"), page.Body.String())
	}

	if api := get("/api/settings"); api.Code != http.StatusForbidden ||
		!strings.Contains(api.Body.String(), "forbidden host") {
		t.Errorf("api: %d %q", api.Code, api.Body.String())
	}
}

// Reached over IPv6, the page links the address in brackets; a link-local one, which only
// works with a zone, is left out.
func TestWrongHostPageIPv6(t *testing.T) {
	t.Parallel()

	handler := testServer().Guard(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	)

	for local, want := range map[string]string{
		"2001:db8::42": "http://[2001:db8::42]/",
		"fe80::42":     "",
	} {
		ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP(local), Port: 80})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "http://evil.example/", nil))

		body := w.Body.String()
		if want != "" && !strings.Contains(body, want) {
			t.Errorf("reached at %s: page %q lacks %q", local, body, want)
		}

		if want == "" && strings.Contains(body, local) {
			t.Errorf("reached at %s: page %q links the link-local address", local, body)
		}
	}
}

// A request that announces a body it never sends must not hold its connection: net/http
// reads the unread body before it answers, and a GET or a refused request was read with
// no deadline at all, so a few such connections filled the connection limit for good.
func TestUnsentBodyDoesNotHoldTheConnection(t *testing.T) {
	t.Parallel()

	const window = 50 * time.Millisecond

	srv := httptest.NewServer(bodyWindow(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiError(w, http.StatusForbidden, "forbidden host")
	}), window))
	defer srv.Close()

	for _, head := range []string{
		"GET /api/info HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\n",
		"HEAD /api/info HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n",
		"POST /api/volume HTTP/1.1\r\nHost: evil.com\r\nContent-Length: 1000\r\n\r\n",
	} {
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}

		_, _ = io.WriteString(conn, head)
		_ = conn.SetReadDeadline(time.Now().Add(40 * window))

		_, err = io.ReadAll(conn) // the answer, then the close
		if err != nil {
			line, _, _ := strings.Cut(head, "\r")
			t.Errorf("%s: connection still held: %v", line, err)
		}

		_ = conn.Close()
	}
}
