// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/stu"
)

func captivePortal(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "http://"+speakerstate.SetupAPAddress+"/?setup=wifi", http.StatusFound)
}

// maxRequestBody caps the body of a mutating request. The JSON/XML we accept is
// tiny (a few settings fields, a station id); anything larger is a mistake or an
// attempt to drive a large allocation on the memory-constrained speaker.
const maxRequestBody = 64 << 10

// Guard wraps the API with the only access controls a LAN-only, login-less service
// still needs: it blocks DNS-rebinding (a Host that isn't this speaker) and CSRF (a
// cross-origin mutating request), and bounds request bodies. Without these, a web
// page a LAN user merely visits could drive POST/PUT endpoints — e.g. repoint the
// speaker at an attacker's MQTT broker via PUT /api/settings, or reflash it
// via POST /api/firmware — from a single drive-by.
//
// It is also put in front of a handler served beside the API on the same port: the UPnP
// renderer's routes, which a rebound page could otherwise drive.
func (s *Server) Guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No page may frame ours: a framed UI under a decoy lets any website the owner
		// visits steer their clicks into the open routes (clickjacking).
		w.Header().Set("X-Frame-Options", "DENY")

		names := s.localNames()
		if !hostAllowed(r.Host, names) {
			// A rebinding attack reaches us under the attacker's own hostname; a
			// legitimate client uses the speaker's IP or its <name>.local.
			if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") {
				wrongHostPage(w, r, names)

				return
			}

			apiError(w, http.StatusForbidden, "forbidden host")

			return
		}

		origin := r.Header.Get("Origin")
		if sameSpeakerOrigin(origin, r.Host, names) {
			// Vary regardless of the outcome would be more correct for shared caches,
			// but this API is no-store and LAN-only; setting it only when we echo keeps
			// the header off every same-origin response.
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}

		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			answerPreflight(w, r, origin, names)

			return
		}

		if msg := crossSiteRefusal(r, origin, names); msg != "" && csrfChecked(r) {
			apiError(w, http.StatusForbidden, msg)

			return
		}

		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
			boundBody(w, r, bodyReadTimeout, uploadIdleTimeout)
		default:
			// Anything else needs nothing here.
		}

		next.ServeHTTP(w, r)
	})
}

// csrfChecked reports whether r must not come from another site: every write, and a GET
// that waits for the press, which is no less a request to the speaker than a POST: an image
// tag on any page would otherwise put its own request in the press lane and supersede the
// owner's waiting one (ADR 0055). Browsers send no Origin on a cross-site image or link, so
// Sec-Fetch-Site decides there; curl sends neither and the speaker's own page says
// same-origin.
func csrfChecked(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
		return true
	case http.MethodGet, http.MethodHead:
		return pressRoute(r)
	default:
		return false
	}
}

// answerPreflight tells a page this speaker served which requests it may send.
func answerPreflight(w http.ResponseWriter, r *http.Request, origin string, names []string) {
	if !sameSpeakerOrigin(origin, r.Host, names) {
		apiError(w, http.StatusForbidden, "cross-origin preflight refused")

		return
	}

	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, PATCH, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept, X-SoundTap-Confirm, "+RequestHeader)
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

// pressRoute reports whether r waits for the press on this speaker or, through the device
// proxy, on the peer it names.
func pressRoute(r *http.Request) bool {
	route := &url.URL{Path: routePath(r.URL.Path), RawQuery: r.URL.RawQuery}

	return needsPress(&http.Request{Method: r.Method, URL: route})
}

// crossSiteRefusal says why a mutating request, or a GET that waits for the press, is CSRF,
// or "" when it is not. Browsers send Origin on every cross-origin mutating request
// (including "simple" text/plain POSTs), so a mismatch means CSRF. Sec-Fetch-Site is the
// belt to Origin's braces on browsers that send it, and the only sign on a cross-site
// image or link, which carries no Origin.
func crossSiteRefusal(r *http.Request, origin string, names []string) string {
	if origin != "" {
		if !sameSpeakerOrigin(origin, r.Host, names) {
			return "cross-origin request refused"
		}

		return ""
	}

	if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" && sfs != "none" {
		return "cross-site request refused"
	}

	return ""
}

// bodyLimit is the most a mutating request to path may carry. A proxied upload to another
// speaker needs the same room as a local one, so it goes by the route path.
func bodyLimit(path string) int64 {
	switch path {
	case firmwareUploadPath:
		return stu.MaxSize // a firmware package, streamed and never stored; stu.ScanBoard caps it too
	case restorePath:
		return backupMaxBytes
	case podcastMergePath:
		return podcastStateMax
	case scenesSyncPath:
		return scenesMaxBytes
	case "/api/speaker/notify":
		return notifyAudioMax // may carry an uploaded audio clip; JSON URL requests stay well under
	}

	return maxRequestBody
}

// bodyReadTimeout is how long a client has to send an ordinary request's body.
const bodyReadTimeout = 30 * time.Second

// BodyDeadline gives every request that brings a body the ordinary window to send it,
// before any route, redirect or refusal sees it. net/http reads what a handler left
// unread (up to 256 KiB) before it answers, with no deadline of its own, so a GET or a
// refused write announcing a body that never comes would hold its connection for good,
// and the connection limit evicts only idle ones. Guard sets the window of a write it
// lets through afresh. Not http.Server.ReadTimeout: a read deadline that passes cancels the
// request, and an event stream or a press wait without a body has to outlive any window.
func BodyDeadline(next http.Handler) http.Handler {
	return bodyWindow(next, bodyReadTimeout)
}

func bodyWindow(next http.Handler, window time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 { // -1 is a chunked body of unknown length
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(window))
		}

		next.ServeHTTP(w, r)
	})
}

// uploadReadTimeout is how long an upload may take to arrive; the device proxy waits as
// long for a peer's.
const uploadReadTimeout = 20 * time.Minute

// boundBody caps the request's size and how long it may take: slow uploads are bounded too.
// Firmware is streamed to NAND and legitimately takes minutes; ordinary JSON gets a much
// tighter window. A request held for a key press is read only after the press, and what
// did not arrive with the headers is still on the socket then, so it gets the press
// window on top. A proxied one goes by the route path, like its size. read is the
// ordinary window (bodyReadTimeout), idle an upload's (uploadIdleTimeout).
func boundBody(w http.ResponseWriter, r *http.Request, read, idle time.Duration) {
	path := routePath(r.URL.Path)
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimit(path))
	deadline := time.Now().Add(read)

	if path == firmwareUploadPath {
		// A client that stops sending but keeps the connection (a phone tab suspended
		// when the screen locks) must not hold the install lock for the full window.
		rc := http.NewResponseController(w)
		end := time.Now().Add(uploadReadTimeout)
		r.Body = &idleBody{ReadCloser: r.Body, rc: rc, end: end, idle: idle, now: time.Now}

		return
	} else if pressRoute(r) {
		deadline = deadline.Add(ConfirmWindow)
	}

	_ = http.NewResponseController(w).SetReadDeadline(deadline)
}

// writeIdleTimeout is how long one piece of a response may take to leave: as long as an
// event stream gives a client that stopped acknowledging (sseWriteTimeout). It is set on
// every write after the stream's own, so a stream's shorter wait (a test's) holds only for
// a handler called directly.
const writeIdleTimeout = sseWriteTimeout

// writePiece is how much of a response is written under one write deadline.
const writePiece = 16 << 10

// WriteProgress puts every response under a write deadline that moves on with each piece
// that leaves. Nothing else bounded a write but the event streams: a client that asks for
// the UI's script and never reads it (a zero receive window) blocked the write for good, and
// the connection limit evicts only idle connections, so a few hosts doing that locked
// everyone out. A handler that waits for a press before it writes is not hurried: the
// deadline is cleared when a request starts and set only to send. It wraps the server's
// whole handler, the UPnP routes on the same port too: net/http keeps a write deadline on
// a kept-alive connection from one request to the next.
func WriteProgress(next http.Handler) http.Handler { return progressWrites(next, writeIdleTimeout) }

func progressWrites(next http.Handler, idle time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pw := &progressWriter{ResponseWriter: w, rc: http.NewResponseController(w), idle: idle}
		_ = pw.rc.SetWriteDeadline(time.Time{}) // a keep-alive connection keeps the last request's

		next.ServeHTTP(pw, r)
		pw.renew() // what is still buffered goes out after the handler returns
	})
}

type progressWriter struct {
	http.ResponseWriter

	rc   *http.ResponseController
	idle time.Duration
}

func (w *progressWriter) Write(data []byte) (int, error) {
	written := 0

	for len(data) > 0 {
		w.renew()

		piece := data[:min(len(data), writePiece)]

		n, err := w.ResponseWriter.Write(piece)
		written += n

		if err != nil {
			return written, err //nolint:wrapcheck // a ResponseWriter wrapper is transparent
		}

		data = data[len(piece):]
	}

	return written, nil
}

// Flush keeps event streams and the install's progress working through the wrapper.
func (w *progressWriter) Flush() { _ = w.FlushError() }

// FlushError hands a failed flush back to http.ResponseController.
func (w *progressWriter) FlushError() error {
	w.renew()

	return w.rc.Flush() //nolint:wrapcheck // a ResponseWriter wrapper is transparent
}

// Unwrap lets http.ResponseController reach the real writer.
func (w *progressWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *progressWriter) renew() { _ = w.rc.SetWriteDeadline(time.Now().Add(w.idle)) }

// uploadIdleTimeout is how long an upload may go without a byte before its read ends.
const uploadIdleTimeout = time.Minute

// idleBody moves the read deadline on before every read: idle from now, never past end.
type idleBody struct {
	io.ReadCloser

	rc   *http.ResponseController
	end  time.Time
	idle time.Duration
	now  func() time.Time
}

func (b *idleBody) Read(buf []byte) (int, error) {
	d := b.now().Add(b.idle)
	if d.After(b.end) {
		d = b.end
	}

	_ = b.rc.SetReadDeadline(d)

	return b.ReadCloser.Read(buf) //nolint:wrapcheck // a Reader passes io.EOF through unchanged
}

// sameSpeakerOrigin reports whether origin is a page this speaker itself served, on any
// of its ports. It is what widens "same-origin" to "same-speaker".
//
// This is a narrow widening, not an opening: the origin's host must still satisfy
// hostAllowed (so a real domain is rejected and DNS rebinding stays blocked) AND match
// the host the client used to reach us. Only another port on this same speaker
// qualifies — never another machine on the LAN.
func sameSpeakerOrigin(origin, host string, names []string) bool {
	if origin == "" {
		return false
	}

	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" {
		return false
	}

	if !hostAllowed(parsed.Host, names) {
		return false
	}

	return strings.EqualFold(hostOnly(parsed.Host), hostOnly(host))
}

// urlHost is addr as a URL's host: an IPv6 address in brackets.
func urlHost(addr netip.Addr) string {
	if addr.Is6() {
		return "[" + addr.String() + "]"
	}

	return addr.String()
}

// hostOnly strips the port and any trailing root dot, so "keuken.local.:80" and
// "keuken.local" compare equal. An IPv6 literal loses its brackets and comes out in its
// one canonical spelling, so "[2001:DB8::1]" and "[2001:db8:0::1]:80" compare equal too.
func hostOnly(hostport string) string {
	host := hostport

	h, _, err := net.SplitHostPort(hostport)
	if err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}

	literal, err := netip.ParseAddr(host)
	if err == nil {
		return literal.String()
	}

	return strings.TrimSuffix(host, ".")
}

// hostAllowed reports whether the request's Host names this speaker: an IP literal,
// localhost (the on-speaker agent), or one of names, the .local names mDNS publishes for
// this speaker. Any other name is rejected, a public domain and a foreign .local alike:
// an attacker on the LAN can answer mDNS for evil.local and rebind it to our IP.
func hostAllowed(hostport string, names []string) bool {
	host := hostOnly(hostport)
	if host == "" {
		return false
	}

	_, err := netip.ParseAddr(host)
	if err == nil || host == "localhost" {
		return true
	}

	for _, n := range names {
		if n != "" && strings.EqualFold(host, strings.TrimSuffix(n, ".")) {
			return true
		}
	}

	return false
}

// wrongHostPage tells a person who opened the speaker under a name it does not answer to
// where it does answer: its IP address and its .local name. It names no page of the
// UI, so a rebinding page learns nothing it could not see by connecting.
func wrongHostPage(w http.ResponseWriter, r *http.Request, names []string) {
	var links []string

	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		host, _, err := net.SplitHostPort(a.String())
		addr, perr := netip.ParseAddr(host)
		// A link-local IPv6 address needs a zone no browser takes in a link.
		if addr = addr.Unmap(); err == nil && perr == nil && !addr.IsLinkLocalUnicast() {
			links = append(links, "http://"+urlHost(addr)+"/")
		}
	}

	if len(names) > 0 && names[0] != "" {
		links = append(links, "http://"+strings.TrimSuffix(names[0], ".")+"/")
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)

	var out strings.Builder
	out.WriteString("<!doctype html><meta charset=utf-8>" +
		"<meta name=viewport content=\"width=device-width\"><title>SoundTap</title>")
	out.WriteString("<p>This speaker does not answer to this name. Open it at:</p><ul>")

	for _, l := range links {
		out.WriteString("<li><a href=\"" + html.EscapeString(l) + "\">" + html.EscapeString(l) + "</a></li>")
	}

	out.WriteString("</ul>")
	_, _ = io.WriteString(w, out.String())
}
