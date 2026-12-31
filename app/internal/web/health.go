// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/bco"
	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/hw/battery"
	"github.com/stein155/soundtap/app/internal/install"
)

// Byte units and the /proc fields the health readings use.
const (
	bytesPerKiB = 1 << 10
	bytesPerMiB = 1 << 20
	bytesPerGiB = 1 << 30
	// utimeField and stimeField index /proc/self/stat after the command name.
	utimeField = 11
	stimeField = 12
	// clockTicksPerSecond is USER_HZ, the unit of /proc's CPU times.
	clockTicksPerSecond = 100
	percent             = 100
)

// Bounds a speaker actually runs into. The ST10 has 128 MiB of RAM and a NAND
// rootfs of a few hundred MiB, and /tmp is a tmpfs — so a log that grows without
// bound eats RAM, not disk, which is why the log budget here is small and separate
// from the disk one.
const (
	// The most an update can need to stage on the persistent volume, where the install
	// refuses one that does not fit: a kernel as large as its 5 MiB partition plus the SPL
	// and U-Boot partitions (2 MiB); the rootfs streams straight to flash. With more free
	// than this no update is refused for room. 32 MiB was more than the whole 31.5 MiB
	// volume, so the warning showed on every speaker all the time.
	diskLowBytes  = 7 << 20
	diskLowPct    = 10
	memLowBytes   = 8 << 20
	logLargeBytes = 4 << 20
	// procManyCount is well above a healthy speaker (~40 processes) and well below
	// anything that would wedge the box, so it fires on a respawn loop, not on load.
	procManyCount = 200
)

// logSource is a runtime log as the speaker names it.
type logSource struct{ name, path string }

// defaultLogFiles are the runtime logs, in the order the support bundle tails them. A
// relative path is under the home directory (Server.logPaths).
func defaultLogFiles() []logSource {
	return []logSource{
		{"install log", "/tmp/soundtap-install.log"},
		{"start log", "/tmp/soundtap-start.log"},
		{"agent log", "/tmp/soundtap.log"},
		// /tmp is gone after a reboot; init keeps the last 32 KiB of each of the last three
		// boots, snapshotted every 15 minutes so a watchdog reset or panic leaves one too.
		{"previous boot log", "previous-boot.log"},
		{"boot log before that", "previous-boot.1.log"},
		{"boot log two back", "previous-boot.2.log"},
		// The ST20 is off the LAN while its BCO flashes, so this is read afterwards.
		{"BCO flash log", "/run/soundtap/bco-flash.log"},
		// The BCO LAN watch runs early; its lines are gone from the agent log tail by the time
		// anyone reads the bundle over USB.
		{"BCO LAN watch", "/run/soundtap/bco-lan.log"},
	}
}

// logFile is a runtime log: path is what the speaker calls it (shown in /api/health and
// the support bundle), file is where this process reads it (sysPath, or the home directory).
type logFile struct{ name, path, file string }

// logPaths is the logs (s.logFiles, defaultLogFiles unless a test replaced them) with the
// relative paths placed under the home directory.
func (s *Server) logPaths() []logFile {
	files := s.logFiles
	if files == nil {
		files = defaultLogFiles()
	}

	out := make([]logFile, 0, len(files))
	for _, lg := range files {
		if filepath.IsAbs(lg.path) {
			out = append(out, logFile{lg.name, lg.path, sysPath(s.sysRoot, lg.path)})
		} else {
			p := filepath.Join(s.homeDir, lg.path)
			out = append(out, logFile{lg.name, p, p})
		}
	}

	return out
}

type diskUsage struct {
	Path       string `json:"path"`
	FreeBytes  uint64 `json:"freeBytes"`
	TotalBytes uint64 `json:"totalBytes"`
}

type memUsage struct {
	TotalBytes     uint64 `json:"totalBytes"`
	AvailableBytes uint64 `json:"availableBytes"`
}

type logUsage struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// health is what /api/health returns: the few resources that, when they run out,
// stop the speaker from updating or from staying up. Warnings are computed here
// rather than in the browser so the UI, the support bundle and MQTT cannot drift
// into disagreeing about what "nearly full" means.
type health struct {
	Disk      diskUsage  `json:"disk"`
	Memory    memUsage   `json:"memory"`
	Processes int        `json:"processes"`
	Logs      []logUsage `json:"logs"`
	AmpFault  bool       `json:"ampFault"`
	// Battery is the Portable's pack and charger; absent on every other model.
	Battery *battery.Status `json:"battery,omitempty"`
	// BCO is the ST20's network card: its transmit and link counters and the driver's flow
	// control (ADR 0031); absent on every other model and with a BCO app without counters.
	BCO *bco.LinkStats `json:"bco,omitempty"`
	// Firewall is FirewallLoaded, FirewallMissing or FirewallNA (firewall.go).
	Firewall              string    `json:"firewall"`
	FirewallRulesetSHA256 string    `json:"firewallRulesetSha256,omitempty"`
	FirewallLANNets       *[]string `json:"firewallLanNets,omitempty"`
	Warnings              []string  `json:"warnings"`
	// Boot is the running boot, for the bench scripts (tools/hil/).
	Boot bootState `json:"boot"`
	// Counters are the restarts, underruns and failed writes since soundtapd started (ADR 0127).
	Counters healthCounters `json:"counters"`
	// firewallReason says why a missing filter is missing, for the support bundle.
	firewallReason string
}

// bootIDFile is the kernel's random id of this boot: every boot has a new one.
const bootIDFile = "/proc/sys/kernel/random/boot_id"

// kernelCmdline is the kernel's command line, a system path (sysPath).
const kernelCmdline = "/proc/cmdline"

// bootState is the running boot as a bench script without a shell needs it (tools/hil/,
// ADR 0119): which boot, which slot, whether soundtapd confirmed it to U-Boot (ADR 0010)
// and how the boot before it ended. The bench scripts read it from /api/health.
// The version endpoint reports build metadata and update capability (ADR 0113).
type bootState struct {
	// ID is /proc/sys/kernel/random/boot_id; empty where the kernel has none.
	ID string `json:"id"`
	// Slot is PING or PONG, the root ubi.mtd= of the kernel command line; empty off NAND.
	Slot string `json:"slot"`
	// Confirmed is true once soundtapd has reset U-Boot's boot count for this boot, a
	// minute after it started; a restarted soundtapd confirms again.
	Confirmed bool `json:"confirmed"`
	// Previous is how the boot before this one ended, as lastboot.go read it from ramoops:
	// reboot, power loss, panic and so on. Empty when nothing was recorded.
	Previous string `json:"previous"`
	// Bootloader is the SPL and U-Boot on NAND by SHA-256, the sums of a build's MLO and
	// u-boot.img; absent off NAND.
	Bootloader *install.BootChain `json:"bootloader,omitempty"`
	// UBootCount is U-Boot's boot count this boot started with, as init read it from SCRATCH2
	// before the confirm cleared it (ADR 0010): 1 when the first start since the last
	// confirmed boot came up. Absent off NAND and where U-Boot counts no boots.
	UBootCount int `json:"ubootCount,omitempty"`
	// ResetCause is what reset the SoC before this boot, from the AM335x's PRM_RSTST as init
	// read and cleared it (ADR 0052): cold, warm-sw, wdt1, external, icepick, several joined
	// by commas in that order when more than one reset came since the last boot that read it
	// (a start that hung before Linux and that WDT1 reset shows wdt1 beside the reset that
	// began it). Absent where init kept none.
	ResetCause string `json:"resetCause,omitempty"`
}

// resetStatusFile is where init.d/soundtap's record_reset_cause keeps PRM_RSTST as it read it.
const resetStatusFile = "/run/soundtap/reset-status"

// resetCause names the bits of a PRM_RSTST value; a bit without a name is "other". Empty
// for no bit set.
func resetCause(status uint32) string {
	// PRM_RSTST's bits (AM335x TRM, PRM_DEVICE), in the order they are listed.
	causes := [...]struct {
		bit  uint32
		name string
	}{
		{1 << 0, "cold"},
		{1 << 1, "warm-sw"},
		{1 << 4, "wdt1"},
		{1 << 5, "external"},
		{1 << 9, "icepick"},
	}

	var names []string

	for _, c := range causes {
		if status&c.bit != 0 {
			names = append(names, c.name)
			status &^= c.bit
		}
	}

	if status != 0 {
		names = append(names, "other")
	}

	return strings.Join(names, ",")
}

// readResetCause is resetCause of the value in resetStatusFile; empty when there is none or
// it is not a 32-bit value.
func readResetCause(root string) string {
	b, err := os.ReadFile(sysPath(root, resetStatusFile))
	if err != nil {
		return ""
	}

	status, err := strconv.ParseUint(strings.TrimSpace(string(b)), 0, 32)
	if err != nil {
		return ""
	}

	return resetCause(uint32(status))
}

// ubootCountFile is where init.d/soundtap's unconfirmed_boot_guard keeps U-Boot's boot count
// for this boot.
const ubootCountFile = "/run/soundtap/uboot-boot-count"

// readUBootCount is the count in ubootCountFile; 0 when there is none or it is not a count.
func readUBootCount(root string) int {
	b, err := os.ReadFile(sysPath(root, ubootCountFile))
	if err != nil {
		return 0
	}

	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n < 0 {
		return 0
	}

	return n
}

// ubootCountWarning is the warning for a boot U-Boot had to start more than once; empty
// for a first start.
func ubootCountWarning(count int) string {
	if count <= 1 {
		return ""
	}

	return fmt.Sprintf("U-Boot started this boot %d times: %d earlier start(s) since the last confirmed boot "+
		"ended before soundtapd confirmed them (a hang reset by the watchdog, a power cut or a reboot in "+
		"the first minute)", count, count-1)
}

// healthCounters are internal/counters' counts and how long they have been counting: each
// starts over with soundtapd, except soundtapdRestarts, which counts this boot's restarts.
type healthCounters struct {
	counters.Snapshot

	// SinceSeconds is how long ago soundtapd started.
	SinceSeconds int64 `json:"sinceSeconds"`
}

func (s *Server) healthCounters() healthCounters {
	return healthCounters{Snapshot: counters.Take(), SinceSeconds: int64(time.Since(s.startedAt).Seconds())}
}

func (s *Server) bootState() bootState {
	read := func(path string) string {
		b, _ := os.ReadFile(path)

		return strings.TrimSpace(string(b))
	}

	boot := bootState{
		ID:         read(sysPath(s.sysRoot, bootIDFile)),
		Confirmed:  s.fw.BootConfirmed(),
		Previous:   read(filepath.Join(s.homeDir, LastBootDir, "how")),
		UBootCount: readUBootCount(s.sysRoot),
		ResetCause: readResetCause(s.sysRoot),
	}

	slot, err := flash.SlotFromCmdline(read(sysPath(s.sysRoot, kernelCmdline)))
	if err == nil {
		boot.Slot = slot.Name
		chain := s.fw.BootChain()
		boot.Bootloader = &chain
	}

	return boot
}

func (d diskUsage) freePct() int {
	if d.TotalBytes == 0 {
		return 0
	}

	return int(min(d.FreeBytes*percent/d.TotalBytes, percent))
}

// low reports a volume without room to stage an update.
func (d diskUsage) low() bool {
	return d.TotalBytes > 0 && (d.FreeBytes < diskLowBytes || d.freePct() < diskLowPct)
}

// addResourceWarnings warns in report of storage, memory, logs and processes running low
// or high.
func (s *Server) addResourceWarnings(report *health) {
	if s.update != nil && s.update.Updatable() && report.Disk.low() {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"only %s free on %s (%d%%) — a firmware update needs room to stage an image",
			humanBytes(report.Disk.FreeBytes), report.Disk.Path, report.Disk.freePct()))
	}

	if report.Memory.TotalBytes > 0 && report.Memory.AvailableBytes < memLowBytes {
		report.Warnings = append(report.Warnings,
			fmt.Sprintf("only %s memory available", humanBytes(report.Memory.AvailableBytes)))
	}

	for _, lg := range report.Logs {
		if lg.Bytes >= logLargeBytes {
			report.Warnings = append(report.Warnings,
				fmt.Sprintf("%s has grown to %s; /tmp is RAM on this speaker", lg.Path, humanBytes(uint64(lg.Bytes))))
		}
	}

	if report.Processes >= procManyCount {
		report.Warnings = append(report.Warnings,
			fmt.Sprintf("%d processes running — something is respawning", report.Processes))
	}
}

// addBattery puts the battery, on a model with one, and what it warns of into report.
func (s *Server) addBattery(report *health) {
	if s.batteryFn == nil {
		return
	}

	status, ok := s.batteryFn()
	if !ok {
		return
	}

	report.Battery = &status

	switch {
	case !status.Present:
		report.Warnings = append(report.Warnings, "the battery pack does not answer: charging is off")
	case status.Fault != 0:
		report.Warnings = append(report.Warnings,
			fmt.Sprintf("the battery pack reports fault 0x%04x: charging is off", status.Fault))
	case status.Low:
		report.Warnings = append(report.Warnings, fmt.Sprintf("battery low: %d %%", status.Level))
	default:
		// A healthy battery warns of nothing.
	}
}

// ramRecoveryBoot says whether this is the WLA's recovery start from memory (soundtap.ram=1,
// install.LivePlan): init then leaves the flash volume unmounted, with nothing wrong with it.
func (s *Server) ramRecoveryBoot() bool {
	cmdline, _ := os.ReadFile(sysPath(s.sysRoot, kernelCmdline))

	return install.HasCmdlineField(string(cmdline), "soundtap.ram=1")
}

// volatileWarning is what the health report says of a /mnt/nv that is the tmpfs: on the
// recovery start from memory that storage is not in use, on any other boot it did not mount.
func (s *Server) volatileWarning() string {
	if s.ramRecoveryBoot() {
		return "the speaker is started from memory to recover it: its own storage is not in use, so it keeps" +
			" no settings, presets or Wi-Fi network past a restart until firmware is installed"
	}

	return "the speaker's own storage does not work: it cannot keep settings, presets or its Wi-Fi network" +
		" past a restart until its storage works again"
}

// volatileStorage says whether /mnt/nv is the tmpfs init mounts when the flash volume does
// not mount read-write (init/storage.sh), going by the mount table in mounts. One that
// cannot be read is no answer, and no warning.
func volatileStorage(mounts string) bool {
	data, _ := os.ReadFile(mounts)
	volatile := false

	for line := range strings.Lines(string(data)) {
		// The last mount on /mnt/nv is the one in use.
		if f := strings.Fields(line); len(f) > 2 && f[1] == "/mnt/nv" {
			volatile = f[2] == "tmpfs"
		}
	}

	return volatile
}

// collectHealth samples the resources. Anything unreadable (a non-Linux dev box, a
// missing log) stays zero and simply produces no warning: a monitor that invents a
// problem when it cannot measure is worse than one that stays quiet.
func (s *Server) collectHealth(ctx context.Context) health {
	report := health{
		Disk:     diskUsage{Path: s.homeDir},
		Logs:     []logUsage{},
		Warnings: []string{},
		Boot:     s.bootState(),
		Counters: s.healthCounters(),
	}

	free, total, err := diskFree(s.homeDir)
	if err == nil {
		report.Disk.FreeBytes, report.Disk.TotalBytes = free, total
	}

	report.Memory = readMeminfo("/proc/meminfo")
	report.Processes = countProcesses("/proc")

	for _, lg := range s.logPaths() {
		fi, err := os.Stat(lg.file)
		if err == nil {
			report.Logs = append(report.Logs, logUsage{Path: lg.path, Bytes: fi.Size()})
		}
	}

	s.addResourceWarnings(&report)

	if w := ubootCountWarning(report.Boot.UBootCount); w != "" {
		report.Warnings = append(report.Warnings, w)
	}

	if w := s.trialWarning(); w != "" {
		report.Warnings = append(report.Warnings, w)
	}

	if s.ampFaultFn != nil && s.ampFaultFn() {
		report.AmpFault = true
		report.Warnings = append(report.Warnings, "amp fault detected: output muted")
	}

	if volatileStorage(sysPath(s.sysRoot, "/proc/mounts")) {
		report.Warnings = append(report.Warnings, s.volatileWarning())
	}

	s.addBattery(&report)

	if st, ok := bco.ReadLinkStats(sysPath(s.sysRoot, "/sys/class/net")); ok {
		report.BCO = &st
	}

	if s.daemonProblems != nil {
		report.Warnings = append(report.Warnings, s.daemonProblems()...)
	}

	report.Warnings = append(report.Warnings, s.storeWarnings()...)

	report.Firewall, report.firewallReason = s.firewallStatus(ctx)
	if report.Firewall == FirewallLoaded && s.firewall != nil {
		var nets []string

		report.FirewallRulesetSHA256, nets = s.firewall.Details(ctx)
		if nets != nil {
			report.FirewallLANNets = &nets
		}
	}

	if report.Firewall == FirewallMissing {
		report.Warnings = append(report.Warnings,
			"the inbound firewall is not loaded: every listening port is open to the network")
	}

	return report
}

func (s *Server) healthInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.health.get(r.Context(), s.collectHealth))
}

// healthFor is how long one /api/health reading answers. A monitor or bench script polling
// in parallel then costs one sampling a second, not one per request; the debug bundle and
// the support archive sample afresh.
const healthFor = time.Second

// healthCache keeps the last reading. Requests that come while one is being taken wait for
// it rather than each taking their own.
type healthCache struct {
	mu     sync.Mutex
	at     time.Time
	report health
	ok     bool
	off    bool // every request samples: tests that change what is sampled and read again
}

func (c *healthCache) get(ctx context.Context, collect func(context.Context) health) health {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.off || !c.ok || time.Since(c.at) >= healthFor {
		c.report, c.at, c.ok = collect(ctx), time.Now(), true
	}

	return c.report
}

// readMeminfo parses MemTotal/MemAvailable (kB) out of /proc/meminfo. A kernel too
// old for MemAvailable falls back to MemFree, which understates what is reclaimable
// but never overstates it.
func readMeminfo(path string) memUsage {
	file, err := os.Open(path)
	if err != nil {
		return memUsage{}
	}
	defer func() { _ = file.Close() }()

	var (
		usage memUsage
		free  uint64
	)
	// Whether the line was there, not whether it is non-zero: MemAvailable 0 is real (the
	// box is out of memory), and replacing it with MemFree hid exactly that.
	haveAvailable := false

	sc := bufio.NewScanner(file)
	for sc.Scan() {
		key, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}

		kibibytes, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 10, 64)
		if err != nil {
			continue
		}

		switch key {
		case "MemTotal":
			usage.TotalBytes = kibibytes * bytesPerKiB
		case "MemAvailable":
			usage.AvailableBytes = kibibytes * bytesPerKiB
			haveAvailable = true
		case "MemFree":
			free = kibibytes * bytesPerKiB
		default:
			// Anything else needs nothing here.
		}
	}

	if !haveAvailable {
		usage.AvailableBytes = free
	}

	return usage
}

// countProcesses counts the numeric entries in /proc. Zero means "could not tell".
func countProcesses(proc string) int {
	entries, err := os.ReadDir(proc)
	if err != nil {
		return 0
	}

	count := 0

	for _, e := range entries {
		_, err := strconv.Atoi(e.Name())
		if err == nil {
			count++
		}
	}

	return count
}

func humanBytes(size uint64) string {
	switch {
	case size >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(size)/bytesPerGiB)
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(size)/bytesPerMiB)
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(size)/bytesPerKiB)
	}

	return fmt.Sprintf("%d B", size)
}

// cpuLine reports CPU use without a shell (production has none): idle against the wall
// clock, this process's own time and the fork count, each since boot. Two bundles a known
// time apart give the interval figures; docs/hardware/hardware-test.md "Measuring CPU" says why idle is
// read against uptime rather than trusting the busy ticks. USER_HZ is 100 on ARM.
func cpuLine(proc string) string {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(proc, name))

		return string(b)
	}
	uptime, _ := strconv.ParseFloat(strings.Fields(read("uptime") + " 0")[0], 64)

	var idle, forks float64

	for line := range strings.SplitSeq(read("stat"), "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) > 4 && f[0] == "cpu":
			idle, _ = strconv.ParseFloat(f[4], 64)
		case len(f) == 2 && f[0] == "processes":
			forks, _ = strconv.ParseFloat(f[1], 64)
		default:
			// Anything else needs nothing here.
		}
	}

	var self float64

	if _, rest, ok := strings.Cut(read("self/stat"), ") "); ok {
		if f := strings.Fields(rest); len(f) > stimeField {
			u, _ := strconv.ParseFloat(f[utimeField], 64)
			s, _ := strconv.ParseFloat(f[stimeField], 64)
			self = u + s
		}
	}

	if uptime <= 0 {
		return "unavailable"
	}

	return fmt.Sprintf("uptime %.0f s, idle %.0f s (busy %.0f%% since boot), soundtapd %.0f s, forks %.0f",
		uptime, idle/clockTicksPerSecond, percent-idle/uptime, self/clockTicksPerSecond, forks)
}

// largestEntries sums the files under each entry of dir and returns the n biggest,
// largest first. Errors inside one entry only make its size an undercount.
func largestEntries(dir string, count int) []logUsage {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	out := make([]logUsage, 0, len(entries))
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())

		var size int64

		_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				fi, err := d.Info()
				if err == nil {
					size += fi.Size()
				}
			}

			return nil
		})
		out = append(out, logUsage{Path: path, Bytes: size})
	}

	slices.SortFunc(out, func(a, b logUsage) int { return cmp.Compare(b.Bytes, a.Bytes) })

	if len(out) > count {
		out = out[:count]
	}

	return out
}
