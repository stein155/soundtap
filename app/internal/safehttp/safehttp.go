// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package safehttp is the shared SSRF-safe HTTP layer: a transport that refuses
// non-public addresses, a request helper that rides out a speaker's not-yet-synced
// clock, and a bounded JSON fetch.
package safehttp

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	dialTimeout         = 10 * time.Second
	maxIdleConns        = 10
	idleConnTimeout     = 30 * time.Second
	tlsHandshakeTimeout = 10 * time.Second
)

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

// LogPrivateURL is LogURL without the query of any URL in text. A private podcast feed, and
// each of its episodes, carries its subscriber's token in a parameter of any name; the path
// still tells which feed or file it was.
func LogPrivateURL(text string) string {
	return urlQuery.ReplaceAllString(LogURL(text), "${1}?<redacted>")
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

// RedactQuery is text with the value of every query parameter that names a credential
// replaced by "<redacted>".
func RedactQuery(text string) string {
	if !strings.ContainsAny(text, "?&;") {
		return text
	}

	return secretQuery.ReplaceAllString(text, "${1}<redacted>")
}

// HTTPStatusError is returned when a fetch gets a non-200 response.
type HTTPStatusError struct {
	URL    string
	Status int
}

func (e HTTPStatusError) Error() string { return LogURL(e.URL) + " status " + strconv.Itoa(e.Status) }
