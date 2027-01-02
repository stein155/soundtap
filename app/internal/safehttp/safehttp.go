// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package safehttp is the shared SSRF-safe HTTP layer: a transport that refuses
// non-public addresses, a request helper that rides out a speaker's not-yet-synced
// clock, and a bounded JSON fetch.
package safehttp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// maxJSON caps a JSON document GetJSON decodes.
const maxJSON = 4 << 20

// The transport SafeTransport builds.
const (
	dialTimeout  = 10 * time.Second
	maxIdleConns = 10
	// idleConnTimeout outlasts the now-playing refresh (45 s plus the lookups), so a station
	// without a title line reaches TuneIn over the connection the last refresh left open.
	idleConnTimeout     = 90 * time.Second
	tlsHandshakeTimeout = 10 * time.Second
	sessionCacheSize    = 64
)

// sessions holds the TLS sessions servers hand out, for every SafeTransport. A new connection
// to a server met before resumes its session and does not verify the certificate chain again,
// the costly part of a handshake on the speaker's ARMv7. It matters for connections that do
// not go back to the pool, such as a station's stream for its title, and for hosts asked less
// often than the idle timeout, such as TuneIn and the cover search on a song change. Every
// SafeTransport verifies against the same system roots, so one cache serves them all; a
// caller that sets its own TLSClientConfig (readahead) brings its own cache.
//
//nolint:gochecknoglobals // process-wide state: one TLS session cache for every outbound client
var sessions = tls.NewLRUClientSessionCache(sessionCacheSize)

// NoteHandshake is a tls.Config.VerifyConnection that logs each full handshake with its host
// through log: the chain verification a resumed session skips is the costly part on the
// speaker's ARMv7, and the line names who made the speaker pay for it.
func NoteHandshake(log func(msg string, args ...any)) func(tls.ConnectionState) error {
	return func(state tls.ConnectionState) error {
		if !state.DidResume {
			log("tls full handshake", "comp", "tls", "host", state.ServerName)
		}

		return nil
	}
}

// WarmRoots loads the system's root certificates now. Go loads them at the first https
// request, which took half a second of an ST20's processor in the middle of the first play
// after a boot (2027-01-02); soundtapd calls this at start, before anything plays.
func WarmRoots() {
	_, _ = x509.SystemCertPool()
}

// How often and how long Do waits for the wall clock to become credible.
const (
	clockPollInterval = 250 * time.Millisecond
	clockWaitLimit    = 30 * time.Second
)

// clock is the wall clock Do waits on; tests fake it and shorten the waits.
type clock struct {
	now         func() time.Time
	poll, limit time.Duration
}

func systemClock() clock {
	return clock{now: time.Now, poll: clockPollInterval, limit: clockWaitLimit}
}

// errNotPublic: the dialer refused an address that is not globally reachable.
var errNotPublic = errors.New("refusing to connect to non-public address")

// Do retries one HTTPS request after an invalid wall clock becomes credible.
// Speakers have no working RTC, so certificate validation can race boot-time NTP.
func Do(ctx context.Context, client *http.Client, req *http.Request) (*http.Response, error) {
	return doOn(ctx, systemClock(), client, req)
}

func doOn(ctx context.Context, clk clock, client *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := client.Do(req) //nolint:gosec // G704: fetching the caller's URL is the point; SafeTransport guards it
	if err == nil {
		return resp, nil
	}

	notBefore, behind := clk.certificateNotYetValid(err)
	if req.URL.Scheme != "https" || !behind || !clk.waitFor(ctx, notBefore) {
		return resp, fmt.Errorf("request: %w", err)
	}

	retry := req.Clone(ctx)
	// http.NoBody carries no GetBody, but there is nothing to replay.
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return resp, fmt.Errorf("request: %w", err)
		}

		retry.Body, err = req.GetBody()
		if err != nil {
			return nil, fmt.Errorf("replay the request body: %w", err)
		}
	}

	resp, err = client.Do(retry) //nolint:gosec // G704: the same request again, through the same client
	if err != nil {
		return resp, fmt.Errorf("request after the clock caught up: %w", err)
	}

	return resp, nil
}

func (c clock) sane(notBefore time.Time) bool {
	t := c.now()

	return t.Year() >= 2020 && !t.Before(notBefore)
}

func (c clock) certificateNotYetValid(err error) (time.Time, bool) {
	var invalid x509.CertificateInvalidError
	if !errors.As(err, &invalid) || invalid.Reason != x509.Expired || invalid.Cert == nil {
		return time.Time{}, false
	}

	return invalid.Cert.NotBefore, c.now().Before(invalid.Cert.NotBefore)
}

func (c clock) waitFor(ctx context.Context, notBefore time.Time) bool {
	ticker := time.NewTicker(c.poll)
	defer ticker.Stop()

	timer := time.NewTimer(c.limit)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		case <-ticker.C:
			if c.sane(notBefore) {
				return true
			}
		}
	}
}

// GetJSON fetches url with client and decodes the (bounded) JSON body into out.
// userAgent sets the User-Agent so GitHub doesn't reject the request.
func GetJSON(ctx context.Context, client *http.Client, userAgent, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}

	req.Header.Set("User-Agent", userAgent)

	resp, err := Do(ctx, client, req)
	if err != nil {
		return err
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return HTTPStatusError{URL: url, Status: resp.StatusCode}
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(out)
	if err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}

	return nil
}

// SafeTransport returns a transport whose dialer refuses any non-public address,
// checked per hop so a 302-to-loopback or a DNS rebind can't slip an internal
// target past a pre-flight hostname check. All release artifacts live on public
// hosts (github.com), so nothing legitimate is affected.
func SafeTransport() *http.Transport {
	return &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout: dialTimeout,
			Control: func(_, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return fmt.Errorf("dial address: %w", err)
				}

				if ip := net.ParseIP(host); ip == nil || !PublicIP(ip) {
					return fmt.Errorf("%w %s", errNotPublic, address)
				}

				return nil
			},
		}).DialContext,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12, ClientSessionCache: sessions, VerifyConnection: NoteHandshake(slog.Info),
		},
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        maxIdleConns,
		IdleConnTimeout:     idleConnTimeout,
		TLSHandshakeTimeout: tlsHandshakeTimeout,
	}
}

// PublicIP reports whether a is globally reachable: not loopback, RFC1918/ULA,
// link-local, multicast, unspecified, or one of IANA's special-purpose ranges that
// are not globally reachable (shared CGNAT space, documentation, benchmarking...).
// TEST-NET-3 matters here: the ST20 USB TAP lives in 203.0.113.0/30.
func PublicIP(a net.IP) bool {
	addr, ok := netip.AddrFromSlice(a)
	if !ok {
		return false
	}

	addr = addr.Unmap()
	if nat64().Contains(addr) {
		// A NAT64 gateway turns 64:ff9b::/96 into the IPv4 address in its last 32 bits,
		// a private one on the gateway's side too: that address is what is reached.
		v4 := addr.As16()

		return PublicIP(net.IPv4(v4[12], v4[13], v4[14], v4[15]))
	}

	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}

	for _, p := range globalExceptions() {
		if p.Contains(addr) {
			return true
		}
	}

	for _, p := range notGlobal() {
		if p.Contains(addr) {
			return false
		}
	}

	return true
}

// From the IANA IPv4 and IPv6 special-purpose address registries ("Globally
// Reachable: False"), minus what the checks above already cover.
func notGlobal() []netip.Prefix {
	return prefixes(
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "3fff::/20", "5f00::/16",
	)
}

// nat64 is the well-known NAT64 prefix (RFC 6052).
func nat64() netip.Prefix { return netip.MustParsePrefix("64:ff9b::/96") }

// Blocks inside notGlobal that the registries mark globally reachable.
func globalExceptions() []netip.Prefix {
	return prefixes(
		"192.0.0.9/32", "192.0.0.10/32",
		"2001:1::1/128", "2001:1::2/128", "2001:3::/32", "2001:4:112::/48", "2001:20::/28", "2001:30::/28",
	)
}

func prefixes(ss ...string) []netip.Prefix {
	ps := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		ps[i] = netip.MustParsePrefix(s)
	}

	return ps
}

// userinfo is the user:password@ part of a URL in text: the authority up to its last @,
// as a URL parser reads it, so a password with an @ in it goes whole.
var userinfo = regexp.MustCompile(`(://)[^/?#\s]+@`)

// secretQuery is a query parameter that names a credential, with its value: token=,
// access_token=, partnertok= (TuneIn's), key=, api_key=, pass=, password=, pwd=, secret=,
// sig=, auth=, and the identifiers partnerid= and serial=. A stream service that does not
// take a login in the user puts it there. Other parameters stay.
var secretQuery = regexp.MustCompile(`(?i)([?&;](?:[a-z0-9.]*[_-])?` +
	`(?:partnertok|token|tok|key|apikey|pass|password|passwd|pwd|secret|sig|signature|auth|` +
	`partnerid|serial)=)[^&#\s"']*`)

// bareQuery is a query parameter that is a value of no name, as a premium stream's listen key
// (stream?<key>): letters, digits, - and _, base64's "=" padding, then the end of the
// parameter, the URL or the text. A value followed by "=" and more is a name; one with other
// characters (a path, a URL) is not taken for a key.
var bareQuery = regexp.MustCompile(`([?&])([0-9A-Za-z_-]{12,}={0,2})([&#;\s"'\\)]|$)`)

// LogURL is text, a URL or a line that holds some, without the user:password@ part of
// any URL in it and without the values of query parameters that name a credential. A
// custom stream may carry its credentials there, and some services put a token in the
// user, so both go: credentials never reach the log (CONTRIBUTING.md).
func LogURL(text string) string {
	if strings.Contains(text, "@") {
		text = userinfo.ReplaceAllString(text, "${1}")
	}

	return RedactQuery(text)
}

// urlQuery is the query of a URL in text, up to where the URL ends: a space, a quote, a
// backslash (an escaped quote) or the fragment.
var urlQuery = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s"'\\?#]*)\?[^\s"'\\#]*`)

// urlPath is the path of a URL in text: from the slash after its host up to its query,
// fragment or end.
var urlPath = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s"'\\?#/]*)(/[^\s"'\\?#]*)`)

// pathSegment is a part of a path between slashes and dots that may be a key: twelve or more
// letters, digits, - and _ (pathKey tells whether it is one).
var pathSegment = regexp.MustCompile(`[0-9A-Za-z_-]{12,}`)

// pathUUID and pathRun are what makes a pathSegment a key: a UUID, or a run of twelve or more
// letters and digits with both in it. A name (the-big-interview-20241226) has neither.
var (
	pathUUID = regexp.MustCompile(`(?i)[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
	pathRun  = regexp.MustCompile(`[0-9A-Za-z]{12,}`)
)

// pathKey says whether a pathSegment reads as a key rather than a name or a number. It goes
// whole: a token with - or _ in it keeps nothing. A name that joins letters and digits
// (TheDaily20241226.mp3) goes too; a token of letters alone stays.
func pathKey(segment string) bool {
	if pathUUID.MatchString(segment) {
		return true
	}

	for _, run := range pathRun.FindAllString(segment, -1) {
		if strings.ContainsAny(run, "0123456789") && strings.Trim(run, "0123456789") != "" {
			return true
		}
	}

	return false
}

// LogPrivateURL is LogURL without the query of any URL in text, and without a part of its
// path that reads as a key. A private podcast feed, and each of its episodes, carries its
// subscriber's token in a parameter of any name, or with some hosts in the path; the rest of
// the path still tells which feed or file it was.
func LogPrivateURL(text string) string {
	text = urlQuery.ReplaceAllString(LogURL(text), "${1}?<redacted>")

	return urlPath.ReplaceAllStringFunc(text, func(address string) string {
		sub := urlPath.FindStringSubmatch(address)

		return sub[1] + pathSegment.ReplaceAllStringFunc(sub[2], func(segment string) string {
			if pathKey(segment) {
				return "<redacted>"
			}

			return segment
		})
	})
}

// HidePrivateURL is err with every URL in its text as LogPrivateURL gives it. Go's client
// puts the whole address in its errors, and the log takes them over; errors.Is and As still
// see err.
func HidePrivateURL(err error) error {
	if err == nil {
		return nil
	}

	return privateURLError{text: LogPrivateURL(err.Error()), err: err}
}

type privateURLError struct {
	text string
	err  error
}

func (e privateURLError) Error() string { return e.text }
func (e privateURLError) Unwrap() error { return e.err }

// RedactQuery is text with the value of every query parameter that names a credential, and
// every nameless query value that reads as a key (bareQuery, bareKey), replaced by
// "<redacted>".
func RedactQuery(text string) string {
	if !strings.ContainsAny(text, "?&;") {
		return text
	}

	text = secretQuery.ReplaceAllString(text, "${1}<redacted>")

	return bareQuery.ReplaceAllStringFunc(text, func(param string) string {
		sub := bareQuery.FindStringSubmatch(param)
		if bareKey(sub[2]) {
			return sub[1] + "<redacted>" + sub[3]
		}

		return param
	})
}

// bareKey says whether a nameless query value reads as a key: it holds letters and digits
// both. A number (a cache-buster) or a word stays.
func bareKey(value string) bool {
	return strings.ContainsAny(value, "0123456789") &&
		strings.ContainsFunc(value, func(r rune) bool { return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' })
}

// HTTPStatusError is returned when a fetch gets a non-200 response.
type HTTPStatusError struct {
	URL    string
	Status int
}

func (e HTTPStatusError) Error() string { return LogURL(e.URL) + " status " + strconv.Itoa(e.Status) }
