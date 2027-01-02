// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

// Fields of a saved Wi-Fi line: SSID and key base64-encoded, then the key as typed.
const (
	wifiSSIDField = iota
	wifiEncodedKeyField
	wifiKeyField
)

// The files the redactor learns the speaker's secrets from, besides the ones in its home
// and on /mnt/nv. Logical paths, read through sysPath.
const (
	// wpa_supplicant's configuration. The Wi-Fi manager hands it the networks over the
	// control socket and writes none here, but a supplicant started by hand may.
	wpaConfFile = "/tmp/wpa_supplicant.conf"
	// The one-shot press token (ADR 0055); soundtapd's confirmTokenPath.
	confirmTokenFile = "/run/soundtap/confirm-token" //nolint:gosec // a file path, not a credential
)

// sysPath maps a logical absolute path onto root, where the absolute system paths the
// support bundle reads (/tmp, /run, /mnt/nv) start: Server.sysRoot, "" (/) on a speaker and
// a fake tree in the redaction test.
func sysPath(root, p string) string { return filepath.Join(root, p) }

// secretLine matches a log line that carries a credential. A daemon or a hand-written
// configuration can put one in the log, and a support bundle is pasted into public issues,
// so the value is replaced rather than the line dropped — the user still sees that a password was set, just not which.
//
// The match runs to end of line rather than to the next space: "Authorization: Bearer
// <token>" would otherwise scrub only the word "Bearer" and ship the token.
//
// No \b in front: "_" is a word character, so sae_password= slipped through. A quote
// may close the key, as in JSON's "password":"x". wifi.conf's PSK_B64= and PSK_HEX= and
// librespot's auth_data carry the key encoded; a plural or an underscored suffix
// (passwords=, PASSWORD_FILE=) is the same key.
var secretLine = regexp.MustCompile(`(?i)(psk|password|passphrase|passwd|secret|token|authorization|` +
	`api[_-]?key|auth[_-]?data)(_[a-z0-9]+|s)?\b"?\s*[:=]\s*.*`)

// urlUserinfo matches the user:password@ part of a URL: the authority up to its last @,
// as a URL parser reads it, so a password with an @ in it goes whole. Custom streams may
// carry credentials there, and an older log may hold a whole stream URL. The user goes
// too: some services put the token in it.
var urlUserinfo = regexp.MustCompile(`(://)[^/?#\s]+@`)

// ssidField matches a network name given as a key, as wpa_supplicant's STATUS ("ssid=...") and the
// bundle's own network section ("ssid       : ...") write it, and wpa_supplicant's
// "SSID 'name'". bssid is a MAC address, not a name, and \b keeps it out.
var (
	ssidField  = regexp.MustCompile(`(?i)(\bssid(?:_b64)?"?\s*[:=]\s*)(.*)`)
	ssidQuoted = regexp.MustCompile(`(?i)(\bssid\s+)('[^'\n]*'|"[^"\n]*")`)
)

// Addresses in text: dotted IPv4, and IPv6 in the global unicast block (2000::/3) so a
// "std::bad" or a clock reading is never taken for one. An IPv6 candidate starts where
// no hex digit or colon comes before it, so the tail of fd12:3456::1 is not one.
var (
	ipv4Text = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ipv6Text = regexp.MustCompile(`(?i)(^|[^0-9a-f:])([23][0-9a-f]{0,3}:[0-9a-f:]*:[0-9a-f]*)`)
)

// macText matches a MAC address written with colons, dashes or the underscores of BlueZ's
// object paths (dev_AA_BB_CC_DD_EE_FF); macAt then checks it is not part of a longer run.
var macText = regexp.MustCompile(`(?i)[0-9a-f]{2}(?::[0-9a-f]{2}){5}|[0-9a-f]{2}(?:-[0-9a-f]{2}){5}|` +
	`[0-9a-f]{2}(?:_[0-9a-f]{2}){5}`)

// eui64Text matches the end of an IPv6 address whose interface identifier is EUI-64: a MAC
// with ff:fe in the middle. A first group of zero may be folded into the "::".
var eui64Text = regexp.MustCompile(`(?i):(?:([0-9a-f]{1,4}):|:)([0-9a-f]{0,2})ff:fe([0-9a-f]{2}):([0-9a-f]{1,4})`)

// keptRanges are addresses that say nothing about where the owner lives: shared address
// space (carrier NAT) and the documentation ranges, which the ST20's USB link uses
// (203.0.113.0/30).
func keptRanges() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("2001:db8::/32"),
	}
}

// globalIPv6 is the IPv6 global unicast range.
func globalIPv6() netip.Prefix { return netip.MustParsePrefix("2000::/3") }

// jwtText matches a JSON web token: three base64url parts, the first a header ("eyJ" is
// base64 of `{"`). TuneIn's partnertok is one.
var jwtText = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)

// podcastLine is a log line that names a podcast's feed or episode, whose query may carry a
// private feed's token; older firmware logged it whole. An episode plays as UPNP.
var podcastLine = regexp.MustCompile(`(?m)^.*(?:podcast|src=UPNP).*$`)

// redactSecrets rewrites credential assignments and URL userinfo to "<redacted>". It is
// the pattern half of redactor.scrub, which every part of the bundle goes through.
func redactSecrets(s string) string {
	s = urlUserinfo.ReplaceAllString(s, "${1}<redacted>@")
	s = safehttp.RedactQuery(s) // a stream's token in its query string
	s = jwtText.ReplaceAllString(s, "<redacted-jwt>")

	return secretLine.ReplaceAllStringFunc(s, func(m string) string {
		i := strings.IndexAny(m, ":=")

		return m[:i+1] + " <redacted>"
	})
}

// secretLiteral is one value this speaker holds that must not leave it, and what the
// bundle says in its place.
type secretLiteral struct {
	value, label string
	// word replaces the value only where it stands alone, not inside a longer word. Names
	// (network names, account names) get it, so a network called "home" leaves "homeDir"
	// alone; keys and tokens do not, since a leaked key costs more than a mangled line.
	word bool
}

// minSecretLen is the shortest value replaced literally. A one- or two-character network
// name would otherwise take that letter out of the whole bundle and identify nobody.
// Keys are longer by rule: a WPA passphrase has at least eight characters.
const minSecretLen = 3

// redactor is the one filter between the speaker and a support bundle: the plain-text
// /api/debug and every file of the archive go through scrub, and nothing else writes
// to either. It knows the speaker's own secrets by value (read from the files that hold
// them when the bundle is asked for) and replaces them wherever they turn up, then
// applies the patterns that catch credentials it was never told about.
type redactor struct {
	literals []secretLiteral // longest first, so a key that contains a name goes whole
	match    *regexp.Regexp  // the literals as one alternation, or nil

	// macs numbers every MAC address the bundle met, by its twelve hex digits in lower
	// case, so one address keeps one placeholder across the text and every file.
	macMu   sync.Mutex
	macs    map[string]int
	serials map[string]int // serial-shaped ids, same lock
	tails   map[string]int // MAC tails of default speaker names, same lock
	devices map[string]int // personal device host names, in lower case, same lock
	// known is knownIDs' matcher, compiled for knownSize ids, knownKeys; same lock.
	known     *regexp.Regexp
	knownKeys []string
	knownSize int
	// multiline is set when a known secret holds a line end: scrub then runs each pattern
	// over the whole text, not line by line.
	multiline bool
}

// newRedactor collects the secrets the bundle must not carry: the Wi-Fi networks and keys
// (wifi.conf, its known list, the live wpa_supplicant.conf and the network the speaker
// is on), the MQTT broker password, the Spotify credentials librespot keeps, the press
// token, a household token older firmware left behind and the paired clients' names.
func (s *Server) newRedactor(ctx context.Context) *redactor {
	collector := &secretCollector{seen: map[string]bool{}}

	nvDir := filepath.Dir(s.homeDir)
	for _, name := range []string{"wifi.conf", "wifi.conf.good", "wifi.conf.corrupt", "wifi.conf.corrupt.1"} {
		collector.wifiConf(filepath.Join(nvDir, name))
	}

	collector.wifiKnown(filepath.Join(nvDir, "wifi.conf.known"))
	collector.wpaConf(sysPath(s.sysRoot, wpaConfFile))

	if s.backend != nil {
		net, err := s.backend.NetworkInfo(ctx)
		if err == nil && net != nil {
			collector.ssid(net.SSID)
		}
	}

	if s.settings != nil {
		collector.add(s.settings.Get().MQTT.Password, "<mqtt-password>", false)
	}

	for _, sub := range []string{"system", "cache"} {
		collector.spotify(filepath.Join(nvDir, "spotify", sub, "credentials.json"))
	}

	collector.file(sysPath(s.sysRoot, confirmTokenFile), "<confirm-token>")
	collector.file(filepath.Join(s.homeDir, "api-token"), "<household-token>")
	collector.file(filepath.Join(s.homeDir, "soloist", "api-key"), "<spotify-key>")
	collector.clients(s.pairs)

	red := newRedactorFrom(collector.out)
	// The device id is the speaker's MAC or its serial: it gets the placeholder of that MAC
	// or serial, wherever the bundle names it. It is learned first, so it is number 1.
	if s.backend != nil {
		info, err := s.backend.Info(ctx)
		if err == nil && info != nil {
			red.learnDeviceID(info.DeviceID)
		}
	}

	// The factory serial (an ST300's or a Wireless Link's is not its device id), the
	// interfaces' MACs and every peer's id from the discovery table are learned too: the
	// patterns miss a serial that is not seventeen characters and a MAC that is all digits,
	// and a file read before the one that names the MAC with separators would keep it.
	// A peer that left the table is caught where a log names it (keyedID).
	red.learnID(s.serial)

	addrs, _ := filepath.Glob(sysPath(s.sysRoot, "/sys/class/net/*/address"))
	for _, path := range addrs {
		raw, err := os.ReadFile(path)
		if key := strings.ReplaceAll(strings.TrimSpace(string(raw)), ":", ""); err == nil &&
			len(key) == 12 && key != "000000000000" {
			red.learnID(key)
		}
	}

	for _, id := range s.knownDeviceIDs() {
		red.learnID(id)
	}

	s.learnOutputIDs(red)

	return red
}

// learnOutputIDs teaches red the Group page's outputs: an AirPlay or Bluetooth output's
// id ends in its MAC.
func (s *Server) learnOutputIDs(red *redactor) {
	if s.outputs == nil {
		return
	}

	rows := s.outputs.Rows()
	for i := range rows {
		_, mac, _ := strings.Cut(rows[i].ID, "-")
		red.learnID(mac)
	}
}

// knownDeviceIDs lists the discovery table's device ids, sorted so the numbering does not
// depend on map order.
func (s *Server) knownDeviceIDs() []string {
	s.devices.mu.Lock()
	defer s.devices.mu.Unlock()

	ids := make([]string, 0, len(s.devices.by))
	for id := range s.devices.by {
		ids = append(ids, id)
	}

	slices.Sort(ids)

	return ids
}

// newRedactorFrom builds the matcher over the collected values.
func newRedactorFrom(literals []secretLiteral) *redactor {
	literals = withEscapedSpellings(literals)
	slices.SortStableFunc(literals, func(a, b secretLiteral) int {
		return cmp.Compare(len(b.value), len(a.value))
	})

	red := &redactor{
		literals: literals,
		macs:     map[string]int{}, serials: map[string]int{}, tails: map[string]int{},
		devices: map[string]int{},
	}
	if len(literals) > 0 {
		alts := make([]string, len(literals))
		for i, l := range literals {
			alts[i] = regexp.QuoteMeta(l.value)
		}

		red.match = regexp.MustCompile(strings.Join(alts, "|"))
		red.multiline = slices.ContainsFunc(literals, func(l secretLiteral) bool {
			return strings.Contains(l.value, "\n")
		})
	}

	return red
}

// withEscapedSpellings adds, for each secret, the spellings it takes once escaped: JSON's
// (health.json and version.json, "&" and "<" included) and a Go quoted string's (the
// daemon's log quotes a value with a quote or a space in it). A password with a quote in
// it went into the bundle whole, because only its raw bytes were looked for.
func withEscapedSpellings(literals []secretLiteral) []secretLiteral {
	out := slices.Clone(literals)
	seen := map[string]bool{}

	for _, lit := range literals {
		seen[lit.value] = true
	}

	for _, lit := range literals {
		var asJSON strings.Builder

		err := json.NewEncoder(&asJSON).Encode(lit.value) // with a newline, which TrimSpace drops
		if err != nil {
			continue
		}

		for _, quoted := range []string{strings.TrimSpace(asJSON.String()), strconv.Quote(lit.value)} {
			escaped := quoted[1 : len(quoted)-1]
			if escaped != "" && !seen[escaped] {
				seen[escaped] = true

				out = append(out, secretLiteral{value: escaped, label: lit.label, word: lit.word})
			}
		}
	}

	return out
}

// scrub is the redaction every byte of a support bundle passes through: the known secrets by
// value, in one pass so a placeholder is never matched again; then JWTs; then the host names of
// personal devices, which carry their owner's name; then the query of a podcast's URL, credential
// assignments and URL userinfo; then network names given as a key; then MAC addresses; then the
// device names in bluetoothctl's output; then public addresses. Private, loopback and link-local
// addresses stay: they say how the speaker sees its network, and not where the owner lives. A MAC
// does say where: the router's BSSID is in public Wi-Fi location databases, so every MAC, the
// speaker's own and its paired phones' too, becomes a numbered placeholder, also inside an address
// that stays.
func (r *redactor) scrub(text string) string {
	// Each pattern runs only on the lines that can hold one of its matches, and the rest is
	// copied (scrubLines). On an ST10 playing Bluetooth every pattern over the whole text took
	// seconds of the one core, and the audio in this same process stuttered for as long.
	lines := cutLines(text)
	if r.multiline {
		lines = scrubLines{text}
	}

	if r.match != nil {
		lines.each(r.mayHoldLiteral, r.replaceLiterals)
	}

	// A JWT goes whole first: its signature may hold a dash-bounded 12-hex or 17-char chunk
	// that scrubBareIDs would otherwise cut out, leaving the rest of the token behind.
	lines.each(holds("eyJ"), func(s string) string { return jwtText.ReplaceAllString(s, "<redacted-jwt>") })
	lines.each(holdsFold(".local"), func(s string) string {
		return deviceHost.ReplaceAllStringFunc(s, r.devicePlaceholder)
	})
	lines.each(mayHoldMAC, func(s string) string {
		r.eachMAC(s, func(_, _ int, key string) { r.macPlaceholderFor(key) })

		return s
	})

	// A peer's id where a log line names it as one, whatever its shape: the peer may have
	// left the discovery table or been seen only in an earlier boot.
	lines = lines.joinSpans()
	lines.each(holdsFold("device", "leader", "follower"), func(s string) string {
		for _, sub := range keyedID.FindAllStringSubmatch(s, -1) {
			r.learnID(sub[1])
		}

		return s
	})

	// Every id met so far, before the patterns: a learned id the patterns would miss (an
	// all-digit MAC, a serial of another length) goes too, and soundtap-<id> keeps its prefix.
	r.replaceKnownIDs(lines)
	r.scrubBareIDs(lines)
	// And every MAC scrubBareIDs met, written bare elsewhere in this text.
	r.replaceKnownIDs(lines)

	lines.each(holds("podcast", "src=UPNP"), func(s string) string {
		return podcastLine.ReplaceAllStringFunc(s, safehttp.LogPrivateURL)
	})

	lines = lines.joinSpans()
	lines.each(mayHoldSecret, redactSecrets)

	lines = lines.joinSpans()
	lines.each(holdsFold("ssid"), func(text string) string {
		text = ssidField.ReplaceAllStringFunc(text, func(m string) string {
			sub := ssidField.FindStringSubmatch(m)

			v := strings.TrimSpace(sub[2])
			if v == "" || isPlaceholder(v) {
				return m
			}

			return sub[1] + "<redacted>"
		})

		return ssidQuoted.ReplaceAllString(text, "${1}'<redacted>'")
	})
	lines.each(mayHoldMAC, r.scrubMACs)
	lines.each(holds("["), scrubBluetoothctl)
	lines.each(func(s string) bool { return strings.Count(s, ".") >= ipv4Dots }, func(s string) string {
		return ipv4Text.ReplaceAllStringFunc(s, publicIPText)
	})
	lines.each(mayHoldIPv6, func(s string) string {
		return ipv6Text.ReplaceAllStringFunc(s, func(m string) string {
			sub := ipv6Text.FindStringSubmatch(m)

			return sub[1] + publicIPText(sub[2])
		})
	})

	// Last: a public address is gone as a whole by now, prefix and all.
	lines.each(holdsFold("ff:fe"), r.scrubEUI64)

	return strings.Join(lines, "")
}

// ipv4Dots is how many dots an IPv4 address holds.
const ipv4Dots = 3

// scrubLines is a text cut after each line end, which scrub runs its patterns over. A pattern
// that cannot match across a line end gives the same text run line by line as run over the
// whole, and the patterns that can (the credential, network-name and keyed-id ones, whose \s
// takes a line end) run over the lines joinSpans joined. A need that misses a match, or a
// pattern that runs across a line end unseen, is a leak or a changed bundle, which
// FuzzScrubByLinesIsScrubWhole holds.
type scrubLines []string

// cutLines cuts text after each line end.
func cutLines(text string) scrubLines { return strings.SplitAfter(text, "\n") }

// scrubYieldBytes is how much text scrub looks at before it lets the other goroutines run. On
// a speaker with one core the audio Mixer shares the processor with it, and the Go scheduler
// otherwise hands the Mixer the processor only when this goroutine is preempted, 10 ms on.
const scrubYieldBytes = 8 << 10

// each replaces every line that need says may hold a match by what scrub makes of it. A text
// of one line is always scrubbed: that is the whole text, as the patterns ran before.
func (l scrubLines) each(need func(string) bool, scrub func(string) string) {
	seen := 0

	for i, line := range l {
		if len(l) == 1 || need(line) {
			l[i] = scrub(line)
		}

		seen += len(line)
		if seen >= scrubYieldBytes {
			seen = 0

			runtime.Gosched()
		}
	}
}

// joinSpans joins the lines a match of secretLine, ssidField, ssidQuoted or keyedID can run
// across. Those cross a line end only inside \s* or \s+, where the last character before it
// that is not white space is the ':' or '=' of the key, or the first one after it is that
// ':' or '=', or the quote of ssidQuoted.
func (l scrubLines) joinSpans() scrubLines {
	out := make(scrubLines, 0, len(l))
	start := 0 // the first line of the span being gathered, joined once it ends

	var last byte // the last character so far that is not white space

	for i, line := range l {
		if i > 0 && last != ':' && last != '=' && !spanStarts(l[i:]) {
			out = append(out, strings.Join(l[start:i], ""))
			start = i
		}

		if c := lastNonSpace(line); c != 0 {
			last = c
		}
	}

	if len(l) > 0 {
		out = append(out, strings.Join(l[start:], ""))
	}

	return out
}

// spanStarts reports whether the first character of lines that is not white space is one a
// match of the patterns joinSpans names can go on with after a line end.
func spanStarts(lines scrubLines) bool {
	for _, line := range lines {
		if i := strings.IndexFunc(line, func(c rune) bool { return !isRegexpSpace(c) }); i >= 0 {
			return strings.IndexByte(`:="'`, line[i]) >= 0
		}
	}

	return false
}

// lastNonSpace is the last byte of line that is not white space, or 0.
func lastNonSpace(line string) byte {
	if i := strings.LastIndexFunc(line, func(c rune) bool { return !isRegexpSpace(c) }); i >= 0 {
		return line[i]
	}

	return 0
}

// isRegexpSpace is \s of Go's regexp: tab, line feed, form feed, carriage return and space.
func isRegexpSpace(c rune) bool { return c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' ' }

// holds is a scrub need: s holds one of words, as they are written.
func holds(words ...string) func(string) bool {
	return func(s string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}

		return false
	}
}

// holdsFold is the need of a case-insensitive pattern: s holds one of words (lower-case
// ASCII) in any case, or a byte outside ASCII, where (?i) also matches the Kelvin sign for
// a k and the long s for an s.
func holdsFold(words ...string) func(string) bool {
	return func(s string) bool { return mayHoldFold(s, words) }
}

func mayHoldFold(text string, words []string) bool {
	if !isASCII(text) {
		return true
	}

	for _, word := range words {
		if !isASCII(word) {
			return true // (?i) may match it in other bytes
		}

		for i := 0; i+len(word) <= len(text); i++ {
			if lowerASCII(text[i]) == word[0] && strings.EqualFold(text[i:i+len(word)], word) {
				return true
			}
		}
	}

	return false
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}

	return true
}

func lowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}

	return c
}

// mayHoldMAC is macText's need: six pairs of hex digits with one separator between them.
func mayHoldMAC(text string) bool {
	const macLen = 17

	for start := 0; start+macLen <= len(text); start++ {
		sep := text[start+2]
		if sep != ':' && sep != '-' && sep != '_' {
			continue
		}

		shaped := true

		for i := range macLen {
			if i%3 == 2 && text[start+i] != sep || i%3 != 2 && !isHex(text[start+i]) {
				shaped = false

				break
			}
		}

		if shaped {
			return true
		}
	}

	return false
}

// mayHoldIPv6 is ipv6Text's need: a 2 or 3 that no hex digit or colon comes before, up to
// three hex digits, a colon, and a second colon after hex digits and colons only.
func mayHoldIPv6(text string) bool {
	for start := range len(text) {
		if (text[start] == '2' || text[start] == '3') &&
			(start == 0 || !isHex(text[start-1]) && text[start-1] != ':') && ipv6Goes(text, start+1) {
			return true
		}
	}

	return false
}

// ipv6Goes reports whether text from at holds up to three hex digits, a colon, and a second
// colon after hex digits and colons only.
func ipv6Goes(text string, at int) bool {
	end := at
	for end < len(text) && end < at+3 && isHex(text[end]) {
		end++
	}

	if end == len(text) || text[end] != ':' {
		return false
	}

	for end++; end < len(text) && (isHex(text[end]) || text[end] == ':'); end++ {
		if text[end] == ':' {
			return true
		}
	}

	return false
}

// mayHoldSecret is redactSecrets' need: a URL's userinfo, a query, a JWT or a key (the words
// start every key secretLine knows).
func mayHoldSecret(text string) bool {
	return strings.Contains(text, "://") || strings.ContainsAny(text, "?&;") || strings.Contains(text, "eyJ") ||
		mayHoldFold(text, []string{"psk", "pass", "secret", "token", "auth", "api"})
}

// mayHoldLiteral reports whether s holds one of the known secrets.
func (r *redactor) mayHoldLiteral(s string) bool {
	for _, l := range r.literals {
		if strings.Contains(s, l.value) {
			return true
		}
	}

	return false
}

// mayHoldBareID is bareID's need: a run of twelve letters and digits.
func mayHoldBareID(text string) bool {
	const macDigits = 12

	run := 0

	for i := range len(text) {
		switch {
		case text[i] >= utf8.RuneSelf:
			return true
		case isAlnumAt(text, i):
			run++
			if run >= macDigits {
				return true
			}
		default:
			run = 0
		}
	}

	return false
}

// bluetoothctl names a device after its owner ("iPhone van Jan"): in its prompt while one is
// connected, and in the lines that add, drop or rename one. bt-ctl.sh of older firmware wrote
// that into the log, and init keeps the last three boots' logs. The address in front of a name
// is a placeholder by the time these run. On a speaker the tags are coloured, the escape raw or
// written by syslogd as ^[.
const btctlColour = `(?:(?:\x1b|\^\[)\[[0-9;]*m)?`

var (
	btctlName = regexp.MustCompile(`(\[` + btctlColour + `(?:NEW|DEL)` + btctlColour + `\] Device <mac-\d+> |` +
		`\[` + btctlColour + `CHG` + btctlColour + `\] Device <mac-\d+> (?:Name|Alias): )[^\n]+`)
	btctlPrompt = regexp.MustCompile(`\[([^\[\]\n]{1,248})\]([>#] )`)
)

// scrubBluetoothctl replaces the device names in bluetoothctl's output with "<bt-name>".
func scrubBluetoothctl(text string) string {
	text = btctlName.ReplaceAllString(text, "${1}<bt-name>")

	return btctlPrompt.ReplaceAllStringFunc(text, func(m string) string {
		sub := btctlPrompt.FindStringSubmatch(m)
		if sub[1] == "bluetooth" || sub[1] == "bluetoothctl" { // its own prompt, no device
			return m
		}

		return "[<bt-name>]" + sub[2]
	})
}

// scrubEUI64 replaces an EUI-64 interface identifier with its MAC's placeholder.
func (r *redactor) scrubEUI64(text string) string {
	return eui64Text.ReplaceAllStringFunc(text, func(match string) string {
		sub := eui64Text.FindStringSubmatch(match)

		var group [4]uint64
		for i := range group {
			// The pattern allows at most four hex digits; a folded group stays zero.
			group[i], _ = strconv.ParseUint(sub[i+1], 16, 16)
		}

		// The universal/local bit is inverted in the identifier.
		key := fmt.Sprintf("%04x%02x%02x%04x", group[0]^universalLocalBit, group[1], group[2], group[3])

		lead := ":"
		if strings.HasPrefix(match, "::") {
			lead = "::" // the folded zero group keeps its "::"
		}

		return lead + r.macPlaceholderFor(key)
	})
}

// universalLocalBit is the bit an EUI-64 identifier inverts in the MAC's first octet.
const universalLocalBit = 0x0200

// eachMAC calls fn with the place and the twelve lower-case hex digits of every
// MAC address in text. A run of more than six octets is not a MAC.
func (*redactor) eachMAC(text string, visit func(start, end int, key string)) {
	for cursor := 0; cursor < len(text); {
		loc := macText.FindStringIndex(text[cursor:])
		if loc == nil {
			return
		}

		start, end := cursor+loc[0], cursor+loc[1]
		if !macAt(text, start, end) {
			// A match starting inside a field name can overlap the actual address.
			cursor = start + 1

			continue
		}

		key := strings.ToLower(strings.NewReplacer(":", "", "-", "", "_", "").Replace(text[start:end]))
		visit(start, end, key)

		cursor = end
	}
}

// scrubMACs replaces every separated MAC address with its numbered placeholder.
func (r *redactor) scrubMACs(text string) string {
	var out strings.Builder

	last := 0

	r.eachMAC(text, func(start, end int, key string) {
		out.WriteString(text[last:start])
		out.WriteString(r.macPlaceholderFor(key))

		last = end
	})

	if last == 0 {
		return text
	}

	out.WriteString(text[last:])

	return out.String()
}

// macAt reports whether text[start:end] stands alone as a MAC: no hex digit right before
// or after it, and no separator that continues the run of octets.
func macAt(text string, start, end int) bool {
	sep := text[start+2]

	if macFollowsHex(text, start, sep) {
		return false
	}

	if end < len(text) {
		after := text[end]
		if isHex(after) || (after == sep && end+1 < len(text) && isHex(text[end+1])) {
			return false
		}
	}

	return true
}

// macFollowsHex distinguishes a preceding address segment from a field like bssid:.
func macFollowsHex(text string, start int, sep byte) bool {
	if start == 0 {
		return false
	}

	separator := start - 1
	if before := text[separator]; before != sep {
		return isHex(before)
	}

	i := separator - 1
	for i >= 0 && isHex(text[i]) {
		i--
	}

	return i < separator-1 && (i < 0 || !isWordRune(rune(text[i])))
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// macPlaceholderFor returns a label that cannot also be a real MAC address.
func (r *redactor) macPlaceholderFor(key string) string {
	r.macMu.Lock()
	defer r.macMu.Unlock()

	number, ok := r.macs[key]
	if !ok {
		number = len(r.macs) + 1
		r.macs[key] = number
	}

	return "<mac-" + strconv.Itoa(number) + ">"
}

// bareID matches a device id written as one run without separators: a MAC (twelve hex
// digits) or the serial the ST10 and ST20 use as their id (seventeen letters and digits;
// an ST10's has a P in it). Any speaker's, own or peer's, so nothing has to be learned
// first. A UUID comes first in the alternation and is matched whole, so the twelve hex
// digits that end it (boot id, UPnP udn, UBI volumes) are left alone. A short commit sha
// is twelve hex digits too and is not told apart: it goes as a MAC, which errs safe.
// Host names are covered by hostID.
var (
	bareID = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b|` +
		`\b(?:[0-9a-f]{12}|[0-9a-z]{17})\b`)
	// hostID is a host name or instance made of the product and an id: soundtap-<id> (avahi,
	// mDNS, the local id) and SoundTouch-<serial>; and an output's cast-<id>, a Cast device's
	// 32 hex digits. The id runs to the end of the label.
	hostID = regexp.MustCompile(`(?i)\b(soundtap|soundtouch|cast)-([0-9a-z]{6,})\b`)
	// defaultName is a speaker's default name: SoundTap, the model and the last six hex
	// digits of its MAC. init.d writes "SoundTap-ST300-a1b2c3", soundtapd's fallback and the
	// app's Add speaker "SoundTap ST10 C3D411", the host name "soundtap-st300-a1b2c3", and
	// mDNS and URLs escape the space. The model is any token of up to three words, so every
	// SoundTouch model (ST30, PORTABLE, SA-5, LIFESTYLE650, UNKNOWN) is covered, not only the
	// four with a profile today. Only a six-hex-digit last word is taken: "SoundTap Kitchen"
	// stays, and a chosen name ending in one (rare) loses that word, which errs safe.
	defaultName = regexp.MustCompile(`(?i)\b(soundtap(?:(?:[ _-]|%20|\\032)[0-9a-z]+){1,3}` +
		`(?:[ _-]|%20|\\032))([0-9a-f]{6})\b`)
)

// scrubBareIDs replaces every bare MAC and serial, and the id inside a soundtap-<id> or
// SoundTouch-<serial> host name or a cast-<id> output, by a numbered placeholder: the same
// id the same number.
func (r *redactor) scrubBareIDs(lines scrubLines) {
	defaultNameStarts := holdsFold("soundtap ", "soundtap_", "soundtap-", "soundtap%20", `soundtap\032`)
	lines.each(defaultNameStarts, func(text string) string {
		return defaultName.ReplaceAllStringFunc(text, func(m string) string {
			sub := defaultName.FindStringSubmatch(m)

			return sub[1] + r.tailPlaceholder(sub[2])
		})
	})

	lines.each(holdsFold("soundtap-", "soundtouch-", "cast-"), func(text string) string {
		return hostID.ReplaceAllStringFunc(text, func(m string) string {
			sub := hostID.FindStringSubmatch(m)
			if !strings.ContainsAny(sub[2], "0123456789") {
				return m // soundtap-netfail, soundtap-root: a name, not an id
			}

			return sub[1] + "-" + r.idPlaceholder(sub[2])
		})
	})

	lines.each(mayHoldBareID, func(text string) string {
		return bareID.ReplaceAllStringFunc(text, func(value string) string {
			if !isID(value) {
				return value
			}

			return r.idPlaceholder(value)
		})
	})
}

// isID excludes UUIDs and words without digits. Seventeen-digit numeric candidates are
// included as serial candidates; shorter numeric counters are kept.
func isID(value string) bool {
	return len(value) != 36 && (len(value) == 17 || strings.Trim(value, "0123456789") != "") &&
		strings.ContainsAny(value, "0123456789")
}

// idPlaceholder is the placeholder of a MAC (twelve hex digits) or of a serial.
func (r *redactor) idPlaceholder(id string) string {
	key := strings.ToLower(id)
	if len(key) == 12 && strings.Trim(key, "0123456789abcdef") == "" {
		return r.macPlaceholderFor(key)
	}

	r.macMu.Lock()
	defer r.macMu.Unlock()

	number, ok := r.serials[key]
	if !ok {
		number = len(r.serials) + 1
		r.serials[key] = number
	}

	return "<serial-" + strconv.Itoa(number) + ">"
}

// tailPlaceholder numbers the MAC tail of a default speaker name, so two speakers in one
// bundle keep two labels.
func (r *redactor) tailPlaceholder(tail string) string {
	r.macMu.Lock()
	defer r.macMu.Unlock()

	key := strings.ToLower(tail)

	number, ok := r.tails[key]
	if !ok {
		number = len(r.tails) + 1
		r.tails[key] = number
	}

	return "<mac-tail-" + strconv.Itoa(number) + ">"
}

// deviceHost is the mDNS host name of a phone, tablet or computer. Apple names one after its
// owner ("iPhone-van-Jan", "Jans-MacBook-Pro"). The browse trace leaves a phone's host out;
// this catches one written anywhere else. A speaker's host (its room, soundtap-<id>) stays.
// No \b in front: it would stop at a letter outside ASCII or an underscore and leave the
// part of the name before it.
var deviceHost = regexp.MustCompile(`(?i)[\pL\pN_-]*(?:iphone|ipad|ipod|macbook|imac|mac(?:-?(?:mini|studio|pro))?\b)` +
	`[\pL\pN_-]*\.local\b`)

// devicePlaceholder numbers a personal device's host name: one device keeps one label.
func (r *redactor) devicePlaceholder(host string) string {
	r.macMu.Lock()
	defer r.macMu.Unlock()

	key := strings.ToLower(host)

	number, ok := r.devices[key]
	if !ok {
		number = len(r.devices) + 1
		r.devices[key] = number
	}

	return "<device-" + strconv.Itoa(number) + ">.local"
}

// learnDeviceID numbers the speaker's own device id first, so its numbering does not
// depend on which spelling the bundle shows first. It is known to be an id, so it skips
// isID's counter test: the device id is a hardware MAC (the AM335x's own, or Ethernet or
// Wi-Fi by model and fallback), and a MAC under an all-digit OUI can be twelve digits.
func (r *redactor) learnDeviceID(id string) {
	id = strings.TrimSpace(id)
	if id != "" && len(id) != 36 && bareID.FindString(id) == id {
		r.idPlaceholder(id)
	}
}

// learnedID is the shape of an id learned from the speaker rather than found by a
// pattern: printable ASCII as packagedSerial accepts it, starting and ending in a letter or
// digit, at least one digit, so a word such as a test's "kitchen" is not taken for one.
var learnedID = regexp.MustCompile(`^[0-9A-Za-z][\x21-\x7e]{4,30}[0-9A-Za-z]$`)

// keyedID is a device id where the daemon's log or JSON names one: device=<id>,
// device_id=<id>, "deviceId":"<id>", leader=<id>. A path (device=/dev/input/event1) or a
// host address is not an id: it starts with a slash or has under six letters and digits.
var keyedID = regexp.MustCompile(`(?i)\b(?:device(?:_?id)?|leader|follower)"?\s*[:=]\s*"?([0-9a-z]{6,32})\b`)

// learnID numbers a serial or device id the speaker knows, whatever its length.
func (r *redactor) learnID(id string) {
	id = strings.TrimSpace(id)
	if learnedID.MatchString(id) && strings.ContainsAny(id, "0123456789") {
		r.idPlaceholder(id)
	}
}

// replaceKnownIDs replaces every MAC (as twelve hex digits: a device id, a BlueZ or sysfs
// name) and serial the redactor has met. An id stands alone: no letter or digit right
// before or after it, so speaker_<id> goes and a longer run does not.
func (r *redactor) replaceKnownIDs(lines scrubLines) {
	known, keys := r.knownIDs()
	if known == nil {
		return
	}

	lines.each(func(s string) bool { return mayHoldFold(s, keys) }, func(s string) string {
		return r.replaceIDs(known, s)
	})
}

// replaceIDs replaces what known matches in text that stands alone.
func (r *redactor) replaceIDs(known *regexp.Regexp, text string) string {
	var out strings.Builder

	last := 0

	for _, loc := range known.FindAllStringIndex(text, -1) {
		if isAlnumAt(text, loc[0]-1) || isAlnumAt(text, loc[1]) {
			continue
		}

		out.WriteString(text[last:loc[0]])
		out.WriteString(r.idPlaceholder(text[loc[0]:loc[1]]))

		last = loc[1]
	}

	if last == 0 {
		return text
	}

	out.WriteString(text[last:])

	return out.String()
}

// isAlnumAt reports whether text has an ASCII letter or digit at i.
func isAlnumAt(text string, i int) bool {
	if i < 0 || i >= len(text) {
		return false
	}

	c := text[i]

	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// knownIDs matches every MAC and serial the redactor has met, longest first so a serial
// that holds a shorter one goes whole, and lists them as met (in lower case). It is compiled
// again only when an id was added.
func (r *redactor) knownIDs() (*regexp.Regexp, []string) {
	r.macMu.Lock()
	defer r.macMu.Unlock()

	size := len(r.macs) + len(r.serials)
	if size == 0 || size == r.knownSize {
		return r.known, r.knownKeys
	}

	keys := make([]string, 0, size)
	for k := range r.macs {
		keys = append(keys, k)
	}

	for k := range r.serials {
		keys = append(keys, k)
	}

	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b))
	})

	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = regexp.QuoteMeta(k)
	}

	r.known, r.knownKeys, r.knownSize = regexp.MustCompile(`(?i)`+strings.Join(quoted, "|")), keys, size

	return r.known, r.knownKeys
}

func (r *redactor) replaceLiterals(text string) string {
	var out strings.Builder

	last := 0

	for _, loc := range r.match.FindAllStringIndex(text, -1) {
		v := text[loc[0]:loc[1]]

		lit := r.lookup(v)
		if lit.word && !standsAlone(text, loc[0], loc[1]) {
			continue
		}

		out.WriteString(text[last:loc[0]])
		out.WriteString(lit.label)

		last = loc[1]
	}

	if last == 0 {
		return text
	}

	out.WriteString(text[last:])

	return out.String()
}

func (r *redactor) lookup(value string) secretLiteral {
	for _, l := range r.literals {
		if l.value == value {
			return l
		}
	}

	return secretLiteral{value: value, label: "<redacted>"}
}

// standsAlone reports whether text[start:end] is not part of a longer word.
func standsAlone(text string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeLastRuneInString(text[:start]); isWordRune(r) {
			return false
		}
	}

	if end < len(text) {
		if r, _ := utf8.DecodeRuneInString(text[end:]); isWordRune(r) {
			return false
		}
	}

	return true
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func isPlaceholder(v string) bool {
	return strings.HasPrefix(v, "<") && strings.HasSuffix(v, ">")
}

// publicIPText replaces a public address with "<public-ip>" and leaves anything else.
func publicIPText(match string) string {
	addr, err := netip.ParseAddr(match)
	if err != nil {
		return match
	}

	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || (addr.Is6() && !globalIPv6().Contains(addr)) {
		return match
	}

	for _, p := range keptRanges() {
		if p.Contains(addr) {
			return match
		}
	}

	return "<public-ip>"
}

// secretCollector gathers the literal secrets, each once, with the encodings they are
// stored in: wifi.conf keeps names and keys in base64, wpa_supplicant writes a name it
// cannot quote in hex.
type secretCollector struct {
	out   []secretLiteral
	seen  map[string]bool
	ssids int
}

func (c *secretCollector) add(v, label string, word bool) {
	for _, form := range []string{v, base64.StdEncoding.EncodeToString([]byte(v)), hex.EncodeToString([]byte(v))} {
		if len(form) < minSecretLen || c.seen[form] {
			continue
		}

		c.seen[form] = true
		c.out = append(c.out, secretLiteral{value: form, label: label, word: word})
	}
}

// ssid adds a network name under a numbered label, so the bundle still tells two
// networks apart without naming either.
func (c *secretCollector) ssid(name string) {
	if len(name) < minSecretLen || c.seen[name] {
		return
	}

	c.ssids++
	c.add(name, fmt.Sprintf("<wifi-ssid-%d>", c.ssids), true)
}

// minClientNameLen is the shortest paired client's name masked in the logs. A short
// name such as "api" or "Bob" would take that word out of every log line; the bundle's
// list of paired clients shows labels only, whatever the length.
const minClientNameLen = 6

// clientLabel is the label the bundle shows for the i-th paired client.
func clientLabel(i int) string { return fmt.Sprintf("<client-name-%d>", i+1) }

// clients adds the paired clients' names under the labels the bundle's list shows: a
// name is whatever its pairer typed, often its owner's.
func (c *secretCollector) clients(pairs *pairedClients) {
	if pairs == nil {
		return
	}

	for i, client := range pairs.list() {
		if len(client.Name) >= minClientNameLen {
			c.add(client.Name, clientLabel(i), true)
		}
	}
}

func (c *secretCollector) psk(key string) { c.add(key, "<wifi-key>", false) }

// file adds a whole small file (a token) as one secret.
func (c *secretCollector) file(path, label string) {
	b, err := os.ReadFile(path)
	if err == nil {
		c.add(strings.TrimSpace(string(b)), label, false)
	}
}

func decodeB64(v string) string {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
	if err != nil {
		return ""
	}

	return string(b)
}

// wifiConf reads wifi.conf's SSID_B64=, PSK_B64= and PSK_HEX= lines.
func (c *secretCollector) wifiConf(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}

	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok || value == "" {
			continue
		}

		switch key {
		case "SSID_B64":
			c.ssid(decodeB64(value))
			c.add(value, "<wifi-ssid>", false)
		case "PSK_B64":
			c.psk(decodeB64(value))
			c.psk(value)
		case "PSK_HEX":
			c.psk(value)
		default:
			// Anything else needs nothing here.
		}
	}
}

// wifiKnown reads wifi.conf.known: "SSID_B64 PSK_B64|- PSK_HEX|-" per line.
func (c *secretCollector) wifiKnown(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}

	for line := range strings.SplitSeq(string(b), "\n") {
		f := strings.Fields(line)
		for field, value := range f {
			if value == "-" {
				continue
			}

			switch field {
			case wifiSSIDField:
				c.ssid(decodeB64(value))
				c.add(value, "<wifi-ssid>", false)
			case wifiEncodedKeyField:
				c.psk(decodeB64(value))
				c.psk(value)
			case wifiKeyField:
				c.psk(value)
			default:
				// Anything else needs nothing here.
			}
		}
	}
}

// wpaConf reads the network blocks of a wpa_supplicant configuration: ssid="name" or ssid=hex,
// psk="passphrase" or psk=hex, and the SAE and EAP secrets.
func (c *secretCollector) wpaConf(path string) {
	file, _, err := openRegular(path) // in /tmp, like the logs
	if err != nil {
		return
	}
	defer func() { _ = file.Close() }()

	b, err := io.ReadAll(io.LimitReader(file, supportFileMax))
	if err != nil {
		return
	}

	for line := range strings.SplitSeq(string(b), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || value == "" {
			continue
		}

		quoted := false

		u, err := strconv.Unquote(value)
		if err == nil {
			value, quoted = u, true
		}

		switch key {
		case "ssid":
			if !quoted {
				raw, err := hex.DecodeString(value)
				if err == nil {
					c.ssid(string(raw))
				}
			}

			c.ssid(value)
		case "psk", "sae_password", "password", "identity", "wep_key0":
			c.psk(value)
		default:
			// Anything else needs nothing here.
		}
	}
}

// spotify reads librespot's stored credentials: the account name and the reusable
// authentication blob.
func (c *secretCollector) spotify(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}

	var cred struct {
		Username string `json:"username"`
		AuthData string `json:"auth_data"`
	}
	if json.Unmarshal(data, &cred) != nil {
		return
	}

	c.add(cred.Username, "<spotify-user>", true)
	c.add(cred.AuthData, "<spotify-credentials>", false)
}
