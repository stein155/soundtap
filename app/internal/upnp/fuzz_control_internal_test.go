// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package upnp

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// What any host on the LAN may send the renderer: SOAP actions with their bodies, GENA
// SUBSCRIBE headers, and the URIs it is asked to play. `go test` runs the seeds;
// `go test -fuzz=FuzzX ./internal/upnp` searches further.

// wellFormed reports whether doc is one well-formed XML document, as a controller parses it.
func wellFormed(doc string) error {
	dec := xml.NewDecoder(strings.NewReader(doc))

	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err //nolint:wrapcheck // the test prints it
		}
	}
}

// ipLiteralURI reports whether the URI a Set(Next)AVTransportURI body names has an IP
// address for its host, or none: only those are tried, so the fuzz never asks DNS.
func ipLiteralURI(body string, uriArg *regexp.Regexp) bool {
	parsed, err := url.Parse(unescapeXML(firstGroup(uriArg, body)))
	if err != nil || parsed.Hostname() == "" {
		return true
	}

	_, err = netip.ParseAddr(parsed.Hostname())

	return err == nil
}

// FuzzAVTransportControl runs one AVTransport action on a renderer that plays a track of
// known length with another queued: whatever the action and body, the answer is a SOAP
// response or fault that parses, and so are the reads a controller makes after it.
func FuzzAVTransportControl(f *testing.F) {
	didl := `&lt;DIDL-Lite&gt;&lt;item&gt;&lt;dc:title&gt;A &amp;amp; B&lt;/dc:title&gt;` +
		`&lt;res duration="0:03:00.5"&gt;x&lt;/res&gt;&lt;/item&gt;&lt;/DIDL-Lite&gt;`

	for _, seed := range [][2]string{
		{actSetAVTransportURI, `<CurrentURI>http://192.168.1.5/a.mp3</CurrentURI><CurrentURIMetaData>` + didl +
			`</CurrentURIMetaData>`},
		{actSetNextAVTransportURI, `<NextURI><![CDATA[http://[fd00::5]:8200/b.flac]]></NextURI>` +
			`<NextURIMetaData><![CDATA[<DIDL-Lite><dc:title>]]></NextURIMetaData>`},
		{actSetAVTransportURI, `<CurrentURI>file:///etc/shadow</CurrentURI>`},
		{"Seek", `<Unit>REL_TIME</Unit><Target>0:01:00</Target>`},
		{"Seek", `<Unit>ABS_TIME</Unit><Target>2562046:59:59.999</Target>`},
		{"SetPlayMode", `<NewPlayMode>SHUFFLE</NewPlayMode>`},
		{"GetPositionInfo", ""},
		{"GetMediaInfo", ""},
		{"Next", ""},
		{"Previous", ""},
		{actPlay, ""},
		{actPause, ""},
		{actStop, ""},
		{"GetCurrentTransportActions", ""},
		{"X\x00<", "<"},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, action, body string) {
		if len(body) > 64<<10 { // readBody refuses it with 400 before any action
			return
		}

		// A host name would be looked up: only an address literal is fed to a URI action, by
		// the name avControl reads from the header.
		name := soapAction(`"` + avTransURN + `#` + action + `"`)
		if (name == actSetAVTransportURI && !ipLiteralURI(body, reURI)) ||
			(name == actSetNextAVTransportURI && !ipLiteralURI(body, reNextURI)) {
			return
		}

		renderer := newTestRenderer(newFakeBackend(statePlaying, 10))
		renderer.uri, renderer.meta = "http://192.168.1.5/a.mp3?x=<&>", Meta{Title: "T<&>", Duration: time.Minute}
		renderer.next, renderer.armed = "http://192.168.1.5/b.mp3", true

		for index, step := range [][2]string{{action, body}, {"GetPositionInfo", ""}, {"GetMediaInfo", ""}} {
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
				"/upnp/control/avtransport", strings.NewReader(step[1]))
			req.Header.Set("SoapAction", `"`+avTransURN+`#`+step[0]+`"`)

			rec := httptest.NewRecorder()
			renderer.avControl(rec, req)

			if rec.Code != http.StatusOK && rec.Code != http.StatusInternalServerError {
				t.Fatalf("step %d %q answered %d", index, step[0], rec.Code)
			}

			err := wellFormed(rec.Body.String())
			if err != nil {
				t.Fatalf("step %d %q answered XML that does not parse (%v): %s", index, step[0], err, rec.Body)
			}
		}

		if uri, _ := renderer.current(); uri != "" && !strings.HasPrefix(uri, "http") {
			t.Fatalf("the renderer took %q", uri)
		}
	})
}

// FuzzRenderingControl runs one RenderingControl action: the volume stays 0..100 and the
// answer parses.
func FuzzRenderingControl(f *testing.F) {
	for _, seed := range [][2]string{
		{actSetVolume, "<Channel>Master</Channel><DesiredVolume>42</DesiredVolume>"},
		{actSetVolume, "<DesiredVolume>-1</DesiredVolume>"},
		{actSetVolume, "<DesiredVolume>9223372036854775808</DesiredVolume>"},
		{actSetMute, "<Channel>LF</Channel><DesiredMute>true</DesiredMute>"},
		{actGetVolume, ""},
		{actGetMute, ""},
		{"Other", ""},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, action, body string) {
		backend := newFakeBackend(statePlaying, 10)
		renderer := newTestRenderer(backend)

		rec := httptest.NewRecorder()
		renderer.rcControl(rec, rcReq(action, body))

		if backend.volume < 0 || backend.volume > maxVolume {
			t.Fatalf("%q %q set the volume to %d", action, body, backend.volume)
		}

		err := wellFormed(rec.Body.String())
		if err != nil {
			t.Fatalf("%q answered XML that does not parse (%v): %s", action, err, rec.Body)
		}
	})
}

// FuzzSubscribe sends one SUBSCRIBE with any CALLBACK, TIMEOUT and SID: a subscription it
// takes sends its events only back to the host that subscribed, for at most 30 minutes.
func FuzzSubscribe(f *testing.F) {
	f.Add("<http://192.0.2.7:8080/cb>", "Second-1800", "", "192.0.2.7:4000")
	f.Add("<http://192.0.2.8/cb><http://192.0.2.7/>", "Second-infinite", "", "192.0.2.7:4000")
	f.Add("<http://[::ffff:192.0.2.7]/>", "Second--5", "", "[::ffff:192.0.2.7]:1")
	f.Add("<http://192.0.2.7@10.0.0.1/>", "Second-9223372036854775807", "", "192.0.2.7:4000")
	f.Add("<>", "", "uuid:x", "192.0.2.7:4000")

	f.Fuzz(func(t *testing.T, callback, timeout, sid, remote string) {
		renderer := newTestRenderer(newFakeBackend(stateStopped, 0))

		req := httptest.NewRequestWithContext(context.Background(), "SUBSCRIBE", "/upnp/event/avtransport", http.NoBody)
		req.RemoteAddr = remote
		req.Header.Set("Callback", callback)
		req.Header.Set("Timeout", timeout)
		req.Header.Set("Sid", sid)
		req.Header.Set("Nt", "upnp:event")

		rec := httptest.NewRecorder()
		renderer.subscribeHandler(avTransURN)(rec, req)

		peer, _, _ := net.SplitHostPort(remote)

		for _, sub := range renderer.events.subs {
			target, err := url.Parse(sub.callback)
			if err != nil || target.Scheme != "http" || !sameAddr(target.Hostname(), peer) {
				t.Fatalf("callback %q kept for a subscriber at %q", sub.callback, remote)
			}

			if left := time.Until(sub.expires); left > maxSubTimeout || left < minSubTimeout-time.Minute {
				t.Fatalf("timeout %q kept the subscription for %v", timeout, left)
			}
		}
	})
}

// FuzzMediaURL holds the URL check every media entry point asks to its promise: an
// accepted URL is http(s) with a host, and neither its address nor any address its name
// resolves to is loopback, link-local or unspecified. Names resolve by a fixed table, so
// the fuzz never asks DNS.
func FuzzMediaURL(f *testing.F) {
	for _, seed := range []string{
		"http://192.168.1.5:8200/a.mp3", "https://stream.example/live", "http://127.0.0.1/api/key",
		"http://[::1]/", "http://[fe80::1%25wlan0]/", "http://[::ffff:127.0.0.1]/", "http://169.254.169.254/",
		"http://loop.example/", "http://0.0.0.0/", "http://192.168.1.5#@127.0.0.1/", "http://a@127.0.0.1/",
		"file:///etc/passwd", "concat:http://a|http://b", "HTTP://LOCALHOST./", "http://x.localhost/",
		"http://2130706433/", "http://0x7f.1/",
	} {
		f.Add(seed)
	}

	table := func(_ context.Context, host string) ([]net.IPAddr, error) {
		switch {
		case strings.Contains(host, "loop"):
			return []net.IPAddr{{IP: net.ParseIP("192.168.1.9")}, {IP: net.IPv6loopback}}, nil
		case strings.Contains(host, "none"):
			return nil, nil
		case strings.Contains(host, "fail"):
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		default:
			return []net.IPAddr{{IP: net.ParseIP("192.168.1.10")}}, nil
		}
	}

	f.Fuzz(func(t *testing.T, raw string) {
		if resolvedMediaErr(context.Background(), table, raw) != nil {
			return
		}

		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != schemeHTTPS) || parsed.Hostname() == "" {
			t.Fatalf("%q passed without an http(s) host", raw)
		}

		host := parsed.Hostname()

		addr, err := netip.ParseAddr(host)
		if err == nil && !fetchableIP(net.IP(addr.WithZone("").Unmap().AsSlice())) {
			t.Fatalf("%q passed with address %s", raw, addr)
		}

		if strings.Contains(host, "loop") {
			t.Fatalf("%q passed while its name resolves to loopback", raw)
		}
	})
}
