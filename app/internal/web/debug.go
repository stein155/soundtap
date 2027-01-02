// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/ubootenv"
	"github.com/stein155/soundtap/app/internal/web/firmware"
)

const (
	// debugLogTail is how much of the end of each log the debug page shows.
	debugLogTail = 32 << 10
	// debugLargestEntries is how many of the largest entries under /mnt/nv it lists.
	debugLargestEntries = 8
	// snapcastStatusTimeout bounds asking Snapcast for its status.
	snapcastStatusTimeout = 2 * time.Second
	// maxKernelLines is how many matching kernel messages it keeps, the newest.
	maxKernelLines = 120
)

// debugBundle is the support bundle (ADR 0055). GET /api/debug is a plain-text snapshot of
// the speaker for an issue report, meant to be opened in a browser
// (http://<speaker>/api/debug); ?download=1 is the archive an owner attaches to a bug
// report (support.go): that text, the whole logs, the previous boot's records, version
// and health. No SSH needed, which a production speaker does not have (ADR 0119). Both
// pass through one redactor (redact.go). Read-only: it changes nothing on the speaker.
func (s *Server) debugBundle(w http.ResponseWriter, r *http.Request) {
	kind := bundleText
	if r.URL.Query().Get("download") != "" {
		kind = bundleArchive
	}

	made, err := s.bundles.get(r.Context(), kind, func(ctx context.Context) bundleMade {
		return s.makeBundle(r.WithContext(ctx), kind)
	})
	if err != nil {
		return // the client went away while it waited: nothing left to tell it
	}

	if made.err != nil {
		s.fail(w, "support bundle failed", made.err)

		return
	}

	header := w.Header()
	header.Set("Cache-Control", "no-store")

	if kind == bundleArchive {
		header.Set("Content-Type", "application/zip")

		stamp := made.at.UTC().Format("20060102-150405")
		header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="soundtap-support-%s.zip"`, stamp))
		header.Set("Content-Length", strconv.Itoa(len(made.body)))
	} else {
		header.Set("Content-Type", "text/plain; charset=utf-8")
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(made.body) // the client went away: nothing left to tell it
}

// makeBundle makes the plain text or the archive, through one redactor.
func (s *Server) makeBundle(r *http.Request, kind bundleKind) bundleMade {
	memory := memoryUse("/proc") // first, so the bundle does not measure itself
	red := s.newRedactor(r.Context())

	text := s.debugText(r, memory)
	if kind == bundleArchive {
		return s.supportArchive(r, text, red)
	}

	return bundleMade{body: []byte(red.scrub(text)), at: time.Now()}
}

// bundleFlight makes one support bundle at a time. A request that comes while a bundle of
// its kind is being made gets that one, and one of the other kind waits until it is done. A
// bundle costs a speaker's one core seconds, and a log follower asking again before the last
// one was done made two at once, which an ST10 playing Bluetooth heard as stutter.
type bundleFlight struct {
	making  sync.Mutex               // held while a bundle is made
	mu      sync.Mutex               // guards pending
	pending [bundleKinds]*bundleCall // the bundle of each kind being made
}

// bundleKind is the plain text of GET /api/debug or the archive of ?download=1.
type bundleKind int

const (
	bundleText bundleKind = iota
	bundleArchive
	bundleKinds // how many kinds there are
)

// bundleCall is one bundle being made; made is set before done closes.
type bundleCall struct {
	done chan struct{}
	made bundleMade
}

// bundleMade is a finished bundle: its body, when it was made, or why it was not.
type bundleMade struct {
	body []byte
	at   time.Time
	err  error
}

// bundleMaxTime bounds making one bundle; a SoundTouch 10 took some 25 s before scrub
// only looked at the lines that can hold a match.
const bundleMaxTime = 2 * time.Minute

// errBundleNotMade is what the waiting requests get when making the bundle panicked.
var errBundleNotMade = errors.New("the support bundle was not made")

// get returns the bundle being made of its kind, or makes one. It returns ctx's error when
// ctx ends while it waits for another request's bundle. A bundle is made for whoever waits
// for it, so makeIt's context does not end when the first client goes away; it ends after
// bundleMaxTime instead, so a step that hangs cannot hold every later bundle back.
func (f *bundleFlight) get(ctx context.Context, kind bundleKind, makeIt func(context.Context) bundleMade) (
	bundleMade, error,
) {
	f.mu.Lock()

	if call := f.pending[kind]; call != nil {
		f.mu.Unlock()

		select {
		case <-call.done:
			return call.made, nil
		case <-ctx.Done():
			return bundleMade{}, ctx.Err() //nolint:wrapcheck // the caller only tells that it ended
		}
	}

	call := &bundleCall{done: make(chan struct{}), made: bundleMade{err: errBundleNotMade}}
	f.pending[kind] = call
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		f.pending[kind] = nil
		f.mu.Unlock()
		close(call.done)
	}()

	f.making.Lock()
	defer f.making.Unlock()

	makeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bundleMaxTime)
	defer cancel()

	call.made = makeIt(makeCtx)

	return call.made, nil
}

// debugText is the plain-text bundle before redaction: version, network, resources,
// boot, audio, multiroom, discovery, the stores, the installer state, the kernel's
// messages and the log tails. memory is memoryUse, read before the bundle was begun.
func (s *Server) debugText(r *http.Request, memory string) string {
	var out strings.Builder
	s.writeDebugHeader(&out, r)
	s.writeDebugNetwork(&out, r)
	s.writeDebugResources(&out, r)
	out.WriteString(memory)
	s.writeDebugBoot(&out)
	s.writeDebugSelfTest(&out)
	s.writeDebugAudio(&out, r)
	s.writeDebugSnapcast(&out, r)
	s.writeDebugOutputs(&out)
	out.WriteString("\n== discovery ==\n")
	s.writeDiscoveryDebug(&out)

	if s.spotify != nil {
		ctx, cancel := context.WithTimeout(r.Context(), spotifyStatusTimeout)
		status := s.spotify.Status(ctx)

		cancel()
		fmt.Fprintf(&out, "spotify    : %s, last error: %s\n", status.Discovery, status.DiscoveryError)
	}

	s.writeDebugStores(&out)
	s.writeDebugPairedClients(&out)

	out.WriteString("\n== firmware install recovery ==\n")
	s.recovery.WriteDebug(&out)

	// The kernel ring buffer, filtered. A driver that fails to bring its hardware up says
	// so here and nowhere else, and on a speaker with no shell that made some questions
	// unanswerable: the WiLink8 Bluetooth controller reports "Reading TI version
	// information failed (-110)" to dmesg, and whether the line before it is a transmit
	// timeout or silence is what separates "the command never went out" from "the
	// controller never answered". Everything, unfiltered, would be pages of boot noise, so
	// this keeps the subsystems whose failures are invisible from userspace. The archive
	// carries the whole ring buffer.
	out.WriteString("\n== kernel messages (filtered) ==\n")
	out.WriteString(kernelMessages(r.Context()))

	for _, lg := range s.logPaths() {
		fmt.Fprintf(&out, "\n== %s (%s) ==\n", lg.name, lg.path)
		// A daemon can echo a credential into the log; the redactor scrubs it with the
		// rest. 32 KiB is about 130 slog lines; 8 KiB was
		// 30, under ten minutes of a busy speaker. The archive carries the whole files.
		out.WriteString(tailFile(lg.file, debugLogTail))
	}

	return out.String()
}

// writeDebugStores gives one line per on-box JSON store: "ok", or what Open found. An
// unreadable file keeps its store read-only (the line says writes are refused), and a
// production speaker has no shell to find that out with.
func (s *Server) writeDebugStores(out *strings.Builder) {
	out.WriteString("\n== on-box stores ==\n")

	for _, store := range s.storeLoadErrs() {
		status := "ok"
		if store.err != nil {
			status = store.err.Error()
		}

		fmt.Fprintf(out, "%-10s : %s\n", store.name, status)
	}
}

// storeLoad is what opening one on-box store found: nil when it read.
type storeLoad struct {
	name string
	err  error
}

// storeLoadErrs is what opening each on-box store found, for the support bundle and the
// self-test after an update.
func (s *Server) storeLoadErrs() []storeLoad {
	var out []storeLoad

	add := func(name string, err error) { out = append(out, storeLoad{name, err}) }
	if s.settings != nil {
		add("settings", s.settings.LoadErr())
	}

	if s.presetsLoadErr != nil {
		add("presets", s.presetsLoadErr())
	}

	if s.recentStore != nil {
		add("recent", s.recentStore.LoadErr())
	}

	if s.favoritesStore != nil {
		add("favorites", s.favoritesStore.LoadErr())
	}

	if s.podcasts != nil {
		add("podcasts", s.podcasts.Store().LoadErr())
	}

	if s.scenes != nil {
		add("scenes", s.scenes.LoadErr())
	}

	if s.pairs != nil {
		add("paired", s.pairs.LoadErr())
	}

	if kept, ok := s.outputs.(interface{ LoadErr() error }); ok {
		add("outputs", kept.LoadErr())
	}

	return out
}

// storeWarnings are the stores that did not read at start-up, for /api/health and "What's
// wrong?": the speaker runs on the defaults of one that was moved aside, and refuses writes
// to one it could not read or that a newer build wrote. Without them the owner saw only
// that a name, an alarm or a preset was gone.
func (s *Server) storeWarnings() []string {
	var out []string

	for _, store := range s.storeLoadErrs() {
		if store.err != nil {
			out = append(out, store.name+" not read at start-up: "+store.err.Error())
		}
	}

	return out
}

func (s *Server) writeDebugHeader(out *strings.Builder, r *http.Request) {
	fmt.Fprint(out, "SoundTap debug bundle\n")
	fmt.Fprintf(out, "version    : %s\n", s.version)

	osVersion, osCommit := s.osBuild()
	fmt.Fprintf(out, "core       : %s %s\n", osVersion, osCommit)
	fmt.Fprintf(out, "updatable  : %v\n", s.update.Updatable())
	fmt.Fprintf(out, "home       : %s\n", s.homeDir)
	fmt.Fprintf(out, "clock      : %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(out, "uptime     : %s\n", time.Since(s.startedAt).Round(time.Second))
	fmt.Fprintf(out, "runtime    : %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(out, "variant    : %s\n", speakerVariant())

	info, err := s.backend.Info(r.Context())
	if err == nil && info != nil {
		fmt.Fprintf(out, "model      : %s\n", info.Type)
		fmt.Fprintf(out, "device id  : %s\n", info.DeviceID)
	}
}

func (s *Server) writeDebugNetwork(out *strings.Builder, r *http.Request) {
	out.WriteString("\n== network ==\n")

	net, err := s.backend.NetworkInfo(r.Context())
	if err == nil && net != nil {
		fmt.Fprintf(out, "type       : %s\n", net.Type)
		fmt.Fprintf(out, "ip         : %s\n", net.IP)

		if net.Type != "ethernet" {
			// No PSK here, ever: this file is meant to be pasted into a public issue.
			fmt.Fprintf(out, "ssid       : %s\n", net.SSID)
			fmt.Fprintf(out, "signal     : %s\n", net.Signal)
		}
	} else {
		fmt.Fprintf(out, "unavailable: %v\n", err)
	}
}

func (s *Server) writeDebugResources(out *strings.Builder, r *http.Request) {
	out.WriteString("\n== resources ==\n")

	health := s.collectHealth(r.Context())
	fmt.Fprintf(out, "disk       : %s free of %s on %s\n",
		humanBytes(health.Disk.FreeBytes), humanBytes(health.Disk.TotalBytes), health.Disk.Path)
	// What fills the persistent volume, by top-level entry: production has no shell to
	// look with, and a full volume silently breaks updates and settings.
	for _, u := range largestEntries(filepath.Dir(s.homeDir), debugLargestEntries) {
		size := uint64(u.Bytes) //nolint:gosec // G115: a file size is never negative
		fmt.Fprintf(out, "disk usage : %s %s\n", humanBytes(size), u.Path)
	}

	fmt.Fprintf(out, "memory     : %s available of %s\n",
		humanBytes(health.Memory.AvailableBytes), humanBytes(health.Memory.TotalBytes))
	fmt.Fprintf(out, "processes  : %d\n", health.Processes)
	fmt.Fprintf(out, "cpu        : %s\n", cpuLine("/proc"))

	if health.firewallReason != "" {
		fmt.Fprintf(out, "firewall   : %s (%s)\n", health.Firewall, health.firewallReason)
	} else {
		fmt.Fprintf(out, "firewall   : %s\n", health.Firewall)
	}
	// The production filter's own subnets, which the bench compares with the address above.
	switch nets := s.firewallLANNets(r.Context()); {
	case nets == nil:
		// No filter loaded, or nft failed: the line above says which.
	case len(nets) == 0:
		out.WriteString("lan subnets: none (the filter answers no IPv4 host)\n")
	default:
		fmt.Fprintf(out, "lan subnets: %s\n", strings.Join(nets, ", "))
	}

	for _, lg := range health.Logs {
		size := uint64(lg.Bytes) //nolint:gosec // G115: a file size is never negative
		fmt.Fprintf(out, "log        : %s (%s)\n", lg.Path, humanBytes(size))
	}

	count := health.Counters
	fmt.Fprintf(out, "counters   : since soundtapd started %s ago: soundtapd restarts %d (this boot), "+
		"daemon restarts %v, buffer underruns %d, ALSA underruns %d, install failures %d, "+
		"BCO flash failures %d, boot confirm retries %d, "+
		"multiroom tap stalls %d (frames dropped %d, late %d), follower silence blocks %d\n",
		time.Duration(count.SinceSeconds)*time.Second, count.SoundtapdRestarts, count.DaemonRestarts,
		count.BufferUnderruns, count.ALSAUnderruns, count.InstallFailures, count.BCOFlashFailures,
		count.BootConfirmRetries, count.TapStalls, count.TapDroppedFrames, count.TapLateFrames,
		count.FollowerSilenceBlocks)

	for _, warn := range health.Warnings {
		fmt.Fprintf(out, "WARNING    : %s\n", warn)
	}
}

func (s *Server) writeDebugBoot(out *strings.Builder) {
	cmdline, _ := os.ReadFile("/proc/cmdline")

	out.WriteString("\n== usb stick at power-on ==\n")
	fmt.Fprintf(out, "this boot  : %s\n", stickResult(string(cmdline)))
	writeDebugLegacyEnv(out, s.fw)

	out.WriteString("\n== display ==\n")
	fmt.Fprintf(out, "panel type : %s\n", panelMarker(string(cmdline)))

	// The last crash, written by soundtapd's goSafe before the restart (ADR 0052).
	raw, err := os.ReadFile(filepath.Join(s.homeDir, PanicLogName))
	if err == nil {
		out.WriteString("\n== last panic ==\n")
		out.Write(raw)
	}

	// What the kernel kept of the previous boot: how it ended, the end of each
	// panic or oops record, and the end of its console log.
	if dir := filepath.Join(s.homeDir, LastBootDir); readFileLine(filepath.Join(dir, "how")) != "<none>" {
		out.WriteString("\n== previous boot ==\n")
		fmt.Fprintf(out, "ended      : %s\n", readFileLine(filepath.Join(dir, "how")))

		names, _ := filepath.Glob(filepath.Join(dir, "*-ramoops-*"))
		for _, name := range names {
			lines := 40
			if strings.HasPrefix(filepath.Base(name), "console-") {
				lines = 20
			}

			fmt.Fprintf(out, "-- %s (last %d lines)\n%s\n", filepath.Base(name), lines, tailLines(name, lines))
		}
	}
}

// writeDebugLegacyEnv says how the U-Boot environment fits the 8 KiB copy the way back to
// Bose writes for Bose's U-Boot, and what it leaves out, so a -27 names its cause without a
// shell on the speaker.
func writeDebugLegacyEnv(out *strings.Builder, fw *firmware.Handler) {
	if fw == nil {
		return
	}

	fit, err := fw.LegacyEnvFit()
	if err != nil {
		fmt.Fprintf(out, "bose env   : not read (%v)\n", err)

		return
	}

	verdict := "fits"
	if !fit.Fits(flash.LegacyEnvMargin) {
		verdict = "does not fit"
	}

	fmt.Fprintf(out, "bose env   : %d of %d bytes with %d kept free for the selection: %s\n",
		fit.Used, ubootenv.LegacySize, flash.LegacyEnvMargin, verdict)

	if len(fit.LeftOut) == 0 {
		return
	}

	fmt.Fprintf(out, "left out   : %d bytes in %d entries\n", fit.Left, len(fit.LeftOut))
	writeDebugNames(out, "retired    : ", fit.Retired, " (removed at the next write)")
	writeDebugNames(out, "unknown    : ", fit.Unknown, "")
}

// writeDebugNames writes up to 20 entry names on one line, never their values.
func writeDebugNames(out *strings.Builder, label string, names []string, note string) {
	const most = 20

	if len(names) == 0 {
		return
	}

	more := ""
	if len(names) > most {
		more = fmt.Sprintf(" and %d more", len(names)-most)
	}

	fmt.Fprintf(out, "%s%s%s%s\n", label, strings.Join(names[:min(most, len(names))], " "), more, note)
}

func (s *Server) writeDebugAudio(out *strings.Builder, r *http.Request) {
	out.WriteString("\n== audio arbiter ==\n")

	bus := os.Getenv("AUDIO_BUS")
	if bus == "" {
		bus = "/run/soundtap/source.pcm"
	}

	fmt.Fprintf(out, "source bus : %s (%s)\n", bus, fifoStatus(bus))
	fmt.Fprintf(out, "asound     : %s\n", readFileLine("/etc/asound.conf")) // first line: bus vs shelby

	mg := s.debugMuteGPIO()
	fmt.Fprintf(out, "mute gpio : %s = %s\n", mg, readFileLine(mg))

	np, err := s.backend.NowPlaying(r.Context())
	if err == nil && np != nil {
		fmt.Fprintf(out, "source     : %s (%s)\n", np.Source, np.PlayStatus)
	}
}

func (s *Server) writeDebugSnapcast(out *strings.Builder, r *http.Request) {
	out.WriteString("\n== snapcast ==\n")
	fmt.Fprintf(out, "local id   : %s\n", s.snapclientID)

	tap := os.Getenv("AUDIO_TAP")
	if tap == "" {
		tap = "/run/soundtap/snapcast.pcm"
	}

	fmt.Fprintf(out, "tap        : %s (%s)\n", tap, fifoStatus(tap))

	if s.multiroom == nil {
		out.WriteString("status     : unavailable (not configured)\n")

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), snapcastStatusTimeout)
	status, err := s.multiroom.GetStatus(ctx)

	cancel()

	if err != nil {
		fmt.Fprintf(out, "status     : unavailable (%v)\n", err)

		return
	}

	clients, connected := 0, 0
	for _, group := range status.Groups {
		clients += len(group.Clients)
		for _, client := range group.Clients {
			if client.Connected {
				connected++
			}
		}
	}

	fmt.Fprintf(out, "status     : %d groups, %d clients, %d connected\n", len(status.Groups), clients, connected)
}

// writeDebugOutputs lists the AirPlay, Cast and Bluetooth devices of the Group page, kept
// and found, with what the page shows of each. Not their names: an owner names headphones
// after a person, and the id says which row a log line is about.
func (s *Server) writeDebugOutputs(out *strings.Builder) {
	if s.outputs == nil {
		return
	}

	out.WriteString("\n== other devices ==\n")

	rows := s.outputs.Rows()
	for i := range rows {
		row := &rows[i]
		fmt.Fprintf(out, "output     : %s %s on=%v state=%s there=%v volume=%d muted=%v delay=%dms\n",
			row.ID, row.Kind, row.Member, cmp.Or(row.State, "found"), row.Connected, row.Percent, row.Muted,
			row.DelayMS)
	}
}

// kernelMessagePrefixes are the subsystems whose failures never reach a userspace log.
// Bluetooth and the serial bus it rides on, the flash the slots live on, the audio path,
// and anything the kernel itself called an error.
func kernelMessagePrefixes() []string {
	return []string{
		"Bluetooth", "hci", "bluetooth",
		"serdev", "omap8250", "8250",
		"nand", "ubi", "mtd", "UBIFS",
		"asoc", "ASoC", "davinci", "mcasp",
		"wlcore", "wl18xx",
		"usb 1-", "cdc_ether", "soundtap_bco", // the ST20 BCO link
	}
}

// kernelMessageWanted reports whether one kernel line belongs in the bundle: anything the
// kernel called an error or a failure, plus everything from the subsystems above.
func kernelMessageWanted(line string) bool {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "error") || strings.Contains(lower, "fail") {
		return true
	}

	for _, prefix := range kernelMessagePrefixes() {
		if strings.Contains(line, prefix) {
			return true
		}
	}

	return false
}

// kernelMessages returns the matching lines of /dev/kmsg's readable twin, newest last.
// /proc/kmsg is a consuming read and must never be used here -- draining it would take
// those messages away from anything else reading the log.
func kernelMessages(ctx context.Context) string {
	raw, err := kernelLog(ctx)
	if err != nil {
		return fmt.Sprintf("unavailable: %v\n", err)
	}

	var keep []string

	for line := range strings.SplitSeq(string(raw), "\n") {
		if line != "" && kernelMessageWanted(line) {
			keep = append(keep, line)
		}
	}

	if len(keep) == 0 {
		return "no matching kernel messages\n"
	}

	if len(keep) > maxKernelLines {
		keep = keep[len(keep)-maxKernelLines:]
	}

	return strings.Join(keep, "\n") + "\n"
}

// kernelLog is the whole kernel ring buffer, live first: /var/log/dmesg is a snapshot from
// boot and misses everything after it.
func kernelLog(ctx context.Context) ([]byte, error) {
	raw, err := exec.CommandContext(ctx, "dmesg").Output()
	if err != nil {
		snap, readErr := os.ReadFile("/var/log/dmesg")
		if readErr == nil {
			return snap, nil
		}

		return nil, fmt.Errorf("dmesg: %w", err)
	}

	return raw, nil
}

// tailLines is the last n lines of a file, or "" when it cannot be read.
func tailLines(path string, count int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")

	return strings.Join(lines[max(0, len(lines)-count):], "\n")
}

// readFileLine returns the first line of a small state file, or "<none>".
func readFileLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "<none>"
	}

	s := strings.TrimSpace(string(b))
	if s == "" {
		return "<empty>"
	}

	return s
}

// speakerVariant names the board this build is running on, the same way the boot
// scripts do: stock "lisa" and mainline "spotty" are the ST20 SCM. Off the
// speaker neither file exists, which is itself the answer.
func speakerVariant() string {
	variant, err := os.ReadFile("/proc/variant")
	if err == nil && strings.TrimSpace(string(variant)) != "" {
		return strings.TrimSpace(string(variant))
	}

	cmdline, err := os.ReadFile("/proc/cmdline")
	if err == nil {
		for f := range strings.FieldsSeq(string(cmdline)) {
			if v, ok := strings.CutPrefix(f, "variant="); ok {
				return v
			}
		}

		return "rhino_sm2 (assumed: no variant= on the kernel command line)"
	}

	return "<not on a speaker>"
}

func (s *Server) debugMuteGPIO() string {
	if s.muteLine == nil {
		return "<unknown: no resolver>"
	}

	return s.muteLine()
}

// tailFile returns at most limit bytes from the end of path, dropping a leading partial
// line when truncated. Missing/empty files yield a short placeholder instead of an error.
func tailFile(path string, limit int64) string {
	file, info, err := openRegular(path)
	if errors.Is(err, errNotRegular) {
		return unreadable
	} else if err != nil {
		return "<none>\n"
	}
	defer file.Close()

	truncated := info.Size() > limit
	if truncated {
		_, seekErr := file.Seek(-limit, io.SeekEnd)
		if seekErr != nil {
			return unreadable
		}
	}

	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return unreadable
	}

	out := string(data)
	if truncated {
		if i := strings.IndexByte(out, '\n'); i >= 0 {
			out = "…(truncated)\n" + out[i+1:]
		}
	}

	if strings.TrimSpace(out) == "" {
		return "<empty>\n"
	}

	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}

	return out
}

func fileExists(path string) bool {
	st, err := os.Stat(path) //nolint:gosec // G703: a marker path the daemon itself names, never request input

	return err == nil && !st.IsDir()
}

// fifoStatus describes the source-bus path for the debug bundle: whether it exists
// and is actually a FIFO (arbiter mode) rather than a stray regular file.
func fifoStatus(path string) string {
	st, err := os.Stat(path) //nolint:gosec // G703: the daemon's own audio paths, never request input
	switch {
	case err != nil:
		return "absent"
	case st.Mode()&os.ModeNamedPipe != 0:
		return "fifo ok"
	default:
		return "exists but not a fifo"
	}
}

// stickResult reads U-Boot's soundtap.recovery=<rc> from the kernel command line (ADR 0130):
// whether the USB-stick gesture was seen at power-on, and what came of it. On a speaker
// without SSH, the ST300's above all, this is the one place an owner can read it.
func stickResult(cmdline string) string {
	for f := range strings.FieldsSeq(cmdline) {
		code, ok := strings.CutPrefix(f, "soundtap.recovery=")
		if !ok {
			continue
		}

		meaning := map[string]string{
			"0":   "installed from the stick",
			"-19": "gesture seen, no USB stick found",
			"-2":  "gesture seen, no Update.stu on the stick",
			"-8":  "gesture seen, the file was refused (not a .stu or not for this speaker)",
			"-74": "gesture seen, a CRC or read-back check failed",
			"-5":  "gesture seen, a read or NAND error",
			"-27": "gesture seen, the environment for Bose's bootloader does not fit its 8 KiB; nothing written",
		}[code]
		if meaning == "" {
			meaning = "gesture seen, error " + code
		}

		return code + " (" + meaning + ")"
	}

	return "no gesture seen"
}

// panelMarker reads U-Boot's soundtap.oled_type=<n> from the kernel command line, the panel
// strap it sampled and the settings soundtapd drives the ST20's and ST30's display with
// (oled.bootPanel: the last one counts). A display report cannot be judged without it.
func panelMarker(cmdline string) string {
	marker := "not reported (no display, or a bootloader that does not read the panel strap; type 0 is used)"

	for f := range strings.FieldsSeq(cmdline) {
		if value, ok := strings.CutPrefix(f, "soundtap.oled_type="); ok {
			marker = value
		}
	}

	return marker
}
