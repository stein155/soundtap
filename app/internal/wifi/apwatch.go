// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wifi

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

// apStartRounding is how finely the time to the first beacon is logged.
const apStartRounding = 100 * time.Millisecond

// apDeafAfter is how long the ST20's setup AP may beacon without receiving a frame or a probe
// before its radio counts as deaf. On 2026-12-23 a healthy one had 40 probes at its first look,
// 12 s after it began, and kept at ~3 a second; the deaf one had none after 120 beacons and none
// a minute later, until a plug pull.
const apDeafAfter = 30 * time.Second

// apWatchQuiet is how many looks apart the setup AP's state is logged when only its running
// counters changed: once a minute at the speaker's 10 s.
const apWatchQuiet = 6

// watchAP logs the setup AP's state every Timing.APWatch while it runs, when anything in it
// changed: wlan1's frame counts on every model, and on the ST20 what the BCO reports in
// bcolink0/bco/ap (soundtap_bco, ADR 0031): beacons and how long the first took from AP_START,
// probe responses, the core's receive counters and each associated client. Its first beacon
// is logged once, with the time since "starting the setup AP". A phone that joins and gets no
// address then shows where its frames stopped: at the radio, the BCO, the link or udhcpd.
// Where the BCO counts beacons the watch also judges the radio once (judgeAP) and reports it
// (Config.RadioHeard): an AP that hears is marked up (setup-ap-up), a deaf one is taken down.
//
// base is the BCO's counters from before the AP started: it counts rx and probes from its
// power-on, not per AP, so only what this AP adds is its own.
func (m *Manager) watchAP(ctx context.Context, started time.Time, base apState) {
	every := m.cfg.Timing.APWatch
	if every <= 0 {
		return
	}

	gen := m.apGen.Add(1)

	safego.Go("wifi-apwatch", func() {
		var lastEvent, lastAll string

		var logged, beaconing time.Time

		verdict := apUndecided
		networks := m.setupScanNetworks()

		for sleep(ctx, every) && m.apGen.Load() == gen && exists(m.state("setup-ap")) {
			state := m.readAPState()
			if ctx.Err() != nil || m.apGen.Load() != gen {
				return // a later transition owns the AP now
			}

			if beaconing.IsZero() && state.counter("beacons") > 0 {
				beaconing = time.Now()

				m.log.Info("setup AP beaconing", "after", time.Since(started).Round(apStartRounding),
					"first_beacon_ms", state.counter("first_beacon_ms"))
			}

			if verdict == apUndecided && !beaconing.IsZero() {
				verdict = m.judgeRadio(&base, &state, networks, time.Since(beaconing))
			}

			// What a phone does logs at once; the counters that change on every look
			// (beacons, probes, the core's) at most every apWatchQuiet looks.
			event, all := state.eventKey(), state.key()
			if worthLogging(event != lastEvent, all != lastAll, time.Since(logged), apWatchQuiet*every) {
				lastEvent, lastAll, logged = event, all, time.Now()

				state.log(m.log.Info)
			}
		}
	})
}

// apVerdict is what the setup AP's counters say of the radio.
type apVerdict int

const (
	apUndecided apVerdict = iota
	apHeard               // it received a frame or a probe, or the scan before it found networks
	apDeaf                // it beaconed for apDeafAfter and received nothing, after a scan that found nothing
)

// judgeAP judges a look at a setup AP that has beaconed for beaconing, against base, the BCO's
// counters when the AP's watch began, and the networks the setup scan before it found. The BCO
// counts what reached its AP (rx) and the probes it answered: a healthy AP sees phones probe
// within seconds, a deaf radio sees nothing however long it beacons. A radio whose scan found
// networks hears, so a quiet room without a probing phone is not taken for a deaf radio.
func judgeAP(base, state *apState, networks int, beaconing time.Duration) apVerdict {
	switch {
	case state.counter("beacons") == 0:
		return apUndecided
	case grew(base, state, "rx") || grew(base, state, "probes") || networks > 0:
		return apHeard
	case beaconing >= apDeafAfter:
		return apDeaf
	default:
		return apUndecided
	}
}

// grew says whether a counter rose since base. A counter base lacks, its read having failed,
// never grew: the BCO's count since its power-on would pass for this AP's.
func grew(base, state *apState, name string) bool {
	before, ok := base.values[name]

	return ok && state.counter(name) > before
}

// setupScanNetworks is how many networks the setup scan found: one "freq:" line in iw's
// output for each.
func (m *Manager) setupScanNetworks() int {
	raw, _ := os.ReadFile(m.cfg.Paths.ScanCache)

	return len(freqLine.FindAllIndex(raw, -1))
}

// judgeRadio judges the radio by a look at the setup AP (judgeAP) and acts on a verdict. An AP
// that hears is up for the front panel and the lamp (setup-ap-up). A deaf one helps nobody: a
// phone cannot find it, and the panel would ask the owner to join it. It is taken down, and the
// saved network tried again, or the AP opened again where there is none, while the LAN watch
// power-cycles the BCO.
func (m *Manager) judgeRadio(base, state *apState, networks int, beaconing time.Duration) apVerdict {
	verdict := judgeAP(base, state, networks, beaconing)
	if verdict == apHeard {
		touch(m.state(setupAPUp))
		m.log.Info("setup AP on the air", "probed", grew(base, state, "probes"), "received", grew(base, state, "rx"),
			"networks", networks)
		m.radioHeard(true)
	}

	if verdict == apDeaf {
		m.log.Warn("setup AP deaf: it beacons but receives nothing; taking it down",
			"beacons", state.counter("beacons"), "beaconing", beaconing.Round(time.Second))
		m.radioHeard(false)
		m.Restart()
	}

	return verdict
}

// worthLogging says whether a look at the setup AP goes into the log: at once when a phone did
// something, and when only the running counters moved, once quiet has passed since the last.
func worthLogging(event, changed bool, since, quiet time.Duration) bool {
	return event || changed && since >= quiet
}

// apState is one look at the setup AP: name/value counters in the order read, and a line per
// client as soundtap_bco writes it. A group of counters is one line too, "name a/b/c" with the
// members named in the name ("core_to_us_rts/ack/probe/null/data/other 0/12/3/40/2/0"): kept as
// it reads, so the status line stays short enough to read.
type apState struct {
	names   []string
	values  map[string]uint64
	groups  map[string]string
	clients [][]string // "client" <mac> then name value pairs
}

// nameValue is a line of one counter: its name and its value.
const nameValue = 2

// bcoAP is the BCO's bco/ap, the counters of an AP the ST20's BCO runs; "" without one.
func (m *Manager) bcoAP() string {
	files, _ := filepath.Glob(filepath.Join(m.cfg.Paths.SysNet, "bcolink*", "bco", "ap"))
	if len(files) == 0 {
		return ""
	}

	return files[0]
}

// readAPState reads wlan1's statistics and, where there is one, the BCO's bco/ap.
func (m *Manager) readAPState() apState {
	state := apState{values: map[string]uint64{}, groups: map[string]string{}}
	stats := filepath.Join(m.cfg.Paths.SysNet, m.cfg.AP, "statistics")

	for _, name := range []string{"rx_packets", "tx_packets", "rx_dropped", "tx_dropped"} {
		if v, ok := readUint(filepath.Join(stats, name)); ok {
			state.add("wlan1_"+name, v)
		}
	}

	file := m.bcoAP()
	if file == "" {
		return state
	}

	raw, err := os.ReadFile(file)
	if err != nil {
		return state
	}

	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		switch {
		case len(fields) >= nameValue && fields[0] == "client":
			state.clients = append(state.clients, fields)
		case len(fields) == nameValue:
			v, err := strconv.ParseUint(fields[1], 0, 64) // the "_last" words come as hex
			if err == nil {
				state.add(fields[0], v)
			} else if isGroup(fields[1]) {
				state.names = append(state.names, fields[0])
				state.groups[fields[0]] = fields[1]
			}
		default:
			// Not a line soundtap_bco writes.
		}
	}

	return state
}

// isGroup says whether a value is a group of counters: decimal numbers joined by "/".
func isGroup(value string) bool {
	for part := range strings.SplitSeq(value, "/") {
		_, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return false
		}
	}

	return strings.Contains(value, "/")
}

func (s *apState) add(name string, v uint64) {
	s.names = append(s.names, name)
	s.values[name] = v
}

func (s *apState) counter(name string) uint64 { return s.values[name] }

// eventKey is what a phone did: which phones are on, the data frames each sent, and what
// reached wlan1 and the SCM.
func (s *apState) eventKey() string {
	var key strings.Builder

	for _, n := range []string{"wlan1_rx_packets", "to_scm"} {
		key.WriteString(n + "=" + strconv.FormatUint(s.values[n], 10) + " ")
	}

	for _, client := range s.clients {
		key.WriteString(client[1])

		for field := nameValue; field+1 < len(client); field += nameValue {
			if client[field] == "rx_data" {
				key.WriteString("/" + client[field+1])
			}
		}

		key.WriteString(" ")
	}

	return key.String()
}

// key is everything a look holds but how long each client has been silent, which changes on
// every look.
func (s *apState) key() string {
	var key strings.Builder

	for _, n := range s.names {
		key.WriteString(n + "=" + s.value(n) + " ")
	}

	for _, client := range s.clients {
		for field := 0; field < len(client); field++ {
			if client[field] == "idle_ms" {
				field++

				continue
			}

			key.WriteString(client[field] + " ")
		}
	}

	return key.String()
}

// log writes the counters as one line and each client as one, the client by the last three
// octets of its address: enough to tell phones apart, not to name one.
func (s *apState) log(info func(msg string, args ...any)) {
	attrs := make([]any, 0, nameValue*len(s.names))
	for _, name := range s.names {
		switch group, ok := s.groups[name]; {
		case ok:
			attrs = append(attrs, name, group)
		case strings.HasSuffix(name, "_last"):
			attrs = append(attrs, name, "0x"+strconv.FormatUint(s.values[name], 16))
		default:
			attrs = append(attrs, name, s.values[name])
		}
	}

	info("setup AP status", attrs...)

	for _, client := range s.clients {
		attrs = []any{"client", shortMAC(client[1])}
		for at := nameValue; at+1 < len(client); at += nameValue {
			attrs = append(attrs, client[at], client[at+1])
		}

		info("setup AP client", attrs...)
	}
}

// value is a counter's value, or a group's as read.
func (s *apState) value(name string) string {
	if group, ok := s.groups[name]; ok {
		return group
	}

	return strconv.FormatUint(s.values[name], 10)
}

// shortMAC is a MAC's last three octets.
func shortMAC(mac string) string {
	const tail = len("77:66:55")
	if len(mac) <= tail {
		return mac
	}

	return "…" + mac[len(mac)-tail:]
}

// readUint reads a sysfs counter.
func readUint(path string) (uint64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}

	v, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)

	return v, err == nil
}
