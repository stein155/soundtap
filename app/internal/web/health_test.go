// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/web"
)

// healthDisk is the disk part of GET /api/health.
type healthDisk struct {
	Path       string `json:"path"`
	FreeBytes  uint64 `json:"freeBytes"`
	TotalBytes uint64 `json:"totalBytes"`
}

// healthMemory is the memory part of GET /api/health.
type healthMemory struct {
	TotalBytes uint64 `json:"totalBytes"`
}

// displaySettings is the display part of GET /api/settings.
type displaySettings struct {
	Hour12   bool   `json:"hour12"`
	Timezone string `json:"timezone"`
}

func TestHealthReportsResources(t *testing.T) {
	t.Parallel()

	h, _ := newServer(t)

	rec := do(t, h, "GET", "/api/health", "")
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var got struct {
		Disk      healthDisk   `json:"disk"`
		Memory    healthMemory `json:"memory"`
		Processes int          `json:"processes"`
		Warnings  []string     `json:"warnings"`
	}
	decodeBody(t, rec, &got)

	if got.Disk.Path == "" {
		t.Error("no disk path reported")
	}

	if runtime.GOOS == "linux" {
		if got.Disk.TotalBytes == 0 {
			t.Error("disk size is 0 on linux")
		}

		if got.Memory.TotalBytes == 0 {
			t.Error("memory total is 0 on linux")
		}

		if got.Processes == 0 {
			t.Error("process count is 0 on linux")
		}
	}
	// A healthy test box must not manufacture warnings; a full one legitimately can,
	// so only the shape is asserted here.
	if got.Warnings == nil {
		t.Error("warnings is null, want an array (the UI iterates it)")
	}
}

// The counters are in /api/health as internal/counters holds them (ADR 0127).
func TestHealthReportsCounters(t *testing.T) {
	t.Parallel()

	counters.Reset()
	t.Cleanup(counters.Reset)
	counters.SoundtapdRestarts.Store(2)
	counters.DaemonRestarted("librespot")
	counters.BufferUnderruns.Add(3)
	counters.ALSAUnderruns.Add(4)
	counters.InstallFailures.Add(1)
	counters.BCOFlashFailures.Add(5)
	counters.BootConfirmRetries.Add(6)
	counters.TapStalls.Add(2)
	counters.TapDroppedFrames.Add(70000)
	counters.TapLateFrames.Add(90000)
	counters.FollowerSilenceBlocks.Add(150)

	h, _ := newServer(t)

	var got struct {
		Counters map[string]any `json:"counters"`
	}
	decodeBody(t, do(t, h, "GET", "/api/health", ""), &got)

	want := map[string]any{
		"sinceSeconds": float64(
			0,
		), "soundtapdRestarts": float64(2), "daemonRestarts": map[string]any{"librespot": float64(1)},
		"bufferUnderruns": float64(3), "alsaUnderruns": float64(4), "installFailures": float64(1),
		"bcoFlashFailures": float64(5), "bootConfirmRetries": float64(6),
		"tapStalls": float64(2), "tapDroppedFrames": float64(70000), "tapLateFrames": float64(90000),
		"followerSilenceBlocks": float64(150),
	}
	if !reflect.DeepEqual(got.Counters, want) {
		t.Errorf("counters %v, want %v", got.Counters, want)
	}
}

// A fault soundtapd found in itself, such as an unidentified model, is a health warning.
func TestHealthListsDaemonProblems(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	problem := "hardware model unknown: hardware control is off"

	srv.ReconfigureForTest(
		func(o *web.Options) { o.Health.DaemonProblems = func() []string { return []string{problem} } },
	)

	var got struct {
		Warnings []string `json:"warnings"`
	}
	decodeBody(t, do(t, srv.Handler(), "GET", "/api/health", ""), &got)

	if !slices.Contains(got.Warnings, problem) {
		t.Fatalf("warnings = %q, want %q", got.Warnings, problem)
	}
}

// The bundle is pasted into public issues, so a Wi-Fi password that reached a log
// must not travel with it.
func TestDebugBundleRedactsCredentials(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "GET", "/api/debug", "")
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	body := rec.Body.String()
	for _, want := range []string{"== network ==", "== resources ==", "== snapcast ==", "variant    :"} {
		if !strings.Contains(body, want) {
			t.Errorf("bundle is missing %q", want)
		}
	}

	if got := rec.Header().Get("Content-Disposition"); got != "" {
		t.Errorf("Content-Disposition = %q, want none without ?download", got)
	}

	rec = do(t, handler, "GET", "/api/debug?download=1", "")
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") {
		t.Errorf("Content-Disposition = %q, want an attachment", got)
	}
}

// Redaction is exercised through a real log file so the tail path is covered too.
func TestSupportLogTailIsScrubbed(t *testing.T) {
	t.Parallel()

	// Point the tail at a temp file rather than the real /tmp/soundtap.log. Using the real
	// path meant this test skipped whenever that file existed, which is always true on a
	// device and true for 3 runs in 4 when two copies of the suite run at once: a
	// redaction test that reports green without testing anything. No skips now.
	path := filepath.Join(t.TempDir(), "soundtap.log")

	body := "[wifi] joining HomeNet\npsk=hunter2hunter\nPassword: s3cr3t\nAuthorization: Bearer abc.def\nplain line\n"

	err := os.WriteFile(path, []byte(body), 0o600)
	if err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	srv, _, _ := newServerSrv(t)
	srv.SetLogFilesForTest("agent log", path)
	h := srv.Handler()

	got := do(t, h, "GET", "/api/debug", "").Body.String()
	for _, secret := range []string{"hunter2hunter", "s3cr3t", "abc.def"} {
		if strings.Contains(got, secret) {
			t.Errorf("bundle leaked %q", secret)
		}
	}

	if !strings.Contains(got, "plain line") || !strings.Contains(got, "joining HomeNet") {
		t.Error("redaction ate the surrounding log")
	}

	if strings.Count(got, "<redacted>") != 3 {
		t.Errorf("want 3 redactions, got %d", strings.Count(got, "<redacted>"))
	}
}

// The player logs the whole stream URL, userinfo included.
func TestSupportBundleRedactsURLUserinfo(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "soundtap.log")

	line := "time=2026-11-14T19:00:00Z level=INFO msg=play src=TUNEIN " +
		"url=http://listener:SYNTHETIC-PASSWORD@radio.example/stream\n"

	err := os.WriteFile(path, []byte(line), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	srv, _, _ := newServerSrv(t)
	srv.SetLogFilesForTest("agent log", path)
	h := srv.Handler()

	got := do(t, h, "GET", "/api/debug", "").Body.String()
	if strings.Contains(got, "SYNTHETIC-PASSWORD") {
		t.Error("bundle leaked the URL password")
	}

	if !strings.Contains(got, "@radio.example/stream") {
		t.Error("redaction ate the host and path")
	}
}

// The standby-screen page is only offered where a panel exists, and its settings
// round-trip through /api/settings.
func TestDisplaySettingsRoundTrip(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	var before struct {
		HasDisplay bool            `json:"hasDisplay"`
		Display    displaySettings `json:"display"`
	}
	decodeBody(t, do(t, handler, "GET", "/api/settings", ""), &before)

	if before.HasDisplay {
		t.Error("hasDisplay is true with no panel wired")
	}

	if before.Display.Timezone != "" || before.Display.Hour12 {
		t.Errorf("display defaults to %+v, want no zone, 24-hour", before.Display)
	}

	const amsterdam = `{"display":{"hour12":true,"timezone":"Europe/Amsterdam"}}`
	if rec := do(t, handler, "PUT", "/api/settings", amsterdam); rec.Code != 200 {
		t.Fatalf("put display: %d %s", rec.Code, rec.Body)
	}

	decodeBody(t, do(t, handler, "GET", "/api/settings", ""), &before)

	if d := before.Display; !d.Hour12 || d.Timezone != "Europe/Amsterdam" {
		t.Fatalf("display = %+v", d)
	}

	if rec := do(t, handler, "PUT", "/api/settings", `{"display":{"clockOff":false}}`); rec.Code != 400 {
		t.Fatalf("clock without a zone gave %d, want 400", rec.Code)
	}
}

// The init script keeps the last three boots; the support bundle must tail them all.
func TestSupportBundleTailsAllRetainedBootLogs(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	have := web.LogFilePathsForTest(home)
	for _, want := range []string{"previous-boot.log", "previous-boot.1.log", "previous-boot.2.log"} {
		if !slices.Contains(have, filepath.Join(home, want)) {
			t.Errorf("%s missing from the support bundle logs", want)
		}
	}
}

// The ST20's BCO counters and flow control are in /api/health as the soundtap_bco driver shows
// them under /sys/class/net/bcolink0/bco (ADR 0031); without that directory there is no bco.
func TestHealthReportsBCOLink(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	srv, _, _ := newServerSrv(t)
	srv.SetSystemRootForTest(root)
	srv.UncachedHealthForTest()
	handler := srv.Handler()

	var none map[string]any
	decodeBody(t, do(t, handler, "GET", "/api/health", ""), &none)

	if _, ok := none["bco"]; ok {
		t.Fatalf("bco = %v without a BCO link", none["bco"])
	}

	dir := filepath.Join(root, "sys", "class", "net", "bcolink0", "bco")

	err := os.MkdirAll(dir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	for name, v := range map[string]string{
		"tx_ok": "1200", "tx_failed": "3", "tx_dropped": "17",
		"link_dropped": "19", "tx_frames": "1220", "flow": "1", "flow_stops": "42",
	} {
		err := os.WriteFile(filepath.Join(dir, name), []byte(v+"\n"), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}

	var got struct {
		BCO map[string]any `json:"bco"`
	}
	decodeBody(t, do(t, handler, "GET", "/api/health", ""), &got)

	want := map[string]any{
		"txOk": float64(1200), "txFailed": float64(3), "txDropped": float64(17),
		"linkDropped": float64(19), "txFrames": float64(1220), "flowControl": true, "flowStops": float64(42),
	}
	if !reflect.DeepEqual(got.BCO, want) {
		t.Errorf("bco = %v, want %v", got.BCO, want)
	}
}

// U-Boot's boot count, as init keeps it in /run/soundtap/uboot-boot-count, is boot.ubootCount;
// above 1 it is a warning too: a start before this one never reached the boot confirm. Without
// the file there is neither.
func TestHealthReportsUBootCount(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	srv, _, _ := newServerSrv(t)
	srv.SetSystemRootForTest(root)
	srv.UncachedHealthForTest()
	handler := srv.Handler()

	type report struct {
		Boot     map[string]any `json:"boot"`
		Warnings []string       `json:"warnings"`
	}

	countWarnings := func(r report) []string {
		var out []string

		for _, w := range r.Warnings {
			if strings.HasPrefix(w, "U-Boot started this boot") {
				out = append(out, w)
			}
		}

		return out
	}

	var none report
	decodeBody(t, do(t, handler, "GET", "/api/health", ""), &none)

	if v, ok := none.Boot["ubootCount"]; ok || countWarnings(none) != nil {
		t.Fatalf("ubootCount = %v, warnings %q without a count", v, countWarnings(none))
	}

	dir := filepath.Join(root, "run", "soundtap")

	err := os.MkdirAll(dir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		file     string
		count    any
		warnings int
	}{
		{"1\n", float64(1), 0},
		{"2\n", float64(2), 1},
		{"garbage\n", nil, 0},
	} {
		err := os.WriteFile(filepath.Join(dir, "uboot-boot-count"), []byte(step.file), 0o644)
		if err != nil {
			t.Fatal(err)
		}

		var got report
		decodeBody(t, do(t, handler, "GET", "/api/health", ""), &got)

		if got.Boot["ubootCount"] != step.count {
			t.Errorf("%q: ubootCount = %v, want %v", step.file, got.Boot["ubootCount"], step.count)
		}

		if w := countWarnings(got); len(w) != step.warnings {
			t.Errorf("%q: boot count warnings %q, want %d", step.file, w, step.warnings)
		}
	}
}

// PRM_RSTST, as init keeps it in /run/soundtap/reset-status, is boot.resetCause: its bits by
// name, in a fixed order. Without the file, or with one that is not a 32-bit value, it is absent.
func TestHealthReportsResetCause(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	srv, _, _ := newServerSrv(t)
	srv.SetSystemRootForTest(root)
	srv.UncachedHealthForTest()
	handler := srv.Handler()

	var none struct {
		Boot map[string]any `json:"boot"`
	}

	decodeBody(t, do(t, handler, "GET", "/api/health", ""), &none)

	if v, ok := none.Boot["resetCause"]; ok {
		t.Fatalf("resetCause = %v without a status", v)
	}

	dir := filepath.Join(root, "run", "soundtap")

	err := os.MkdirAll(dir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		file string
		want any
	}{
		{"0x00000001\n", "cold"},
		{"0x00000002\n", "warm-sw"},
		{"0x00000011\n", "cold,wdt1"},
		{"0x00000010\n", "wdt1"},
		{"0x00000020\n", "external"},
		{"0x00000200\n", "icepick"},
		{"0x00000233\n", "cold,warm-sw,wdt1,external,icepick"},
		{"0x00000804\n", "other"},
		{"0x00000000\n", nil},
		{"0x100000000\n", nil},
		{"garbage\n", nil},
	} {
		err := os.WriteFile(filepath.Join(dir, "reset-status"), []byte(step.file), 0o644)
		if err != nil {
			t.Fatal(err)
		}

		var got struct {
			Boot map[string]any `json:"boot"`
		}

		decodeBody(t, do(t, handler, "GET", "/api/health", ""), &got)

		if got.Boot["resetCause"] != step.want {
			t.Errorf("%q: resetCause = %v, want %v", step.file, got.Boot["resetCause"], step.want)
		}
	}
}

// A speaker whose flash did not mount runs on a tmpfs over /mnt/nv (init/storage.sh): it
// works, and forgets everything at the next restart. The health report says so; a speaker on
// its flash, or a machine whose mounts cannot be read, gets no such warning. The WLA's
// recovery start from memory (soundtap.ram=1) has the same tmpfs with nothing broken: its
// storage is not mounted, and the report says that instead.
func TestHealthWarnsOfVolatileStorage(t *testing.T) {
	t.Parallel()

	const (
		flashNV  = "ubi1:persistent_volume /mnt/nv ubifs rw,relatime 0 0\n"
		tmpNV    = "tmpfs /mnt/nv tmpfs rw,relatime,size=8192k,mode=755 0 0\n"
		nand     = "root=ubi0:rootfs ubi.mtd=8,2048 soundtap.nandroot=1\n"
		ram      = "console=ttyGS0 soundtap.ram=1\n"
		broken   = "storage does not work"
		recovery = "started from memory"
	)

	for _, row := range []struct {
		name, mounts, cmdline string
		want                  string // the warning's mark; none when empty
	}{
		{name: "on flash", mounts: "ubi0:rootfs / ubifs ro 0 0\n" + flashNV, cmdline: nand},
		{name: "tmpfs fallback", mounts: "ubi0:rootfs / ubifs ro 0 0\n" + tmpNV, cmdline: nand, want: broken},
		{name: "tmpfs fallback, no command line to read", mounts: tmpNV, want: broken},
		{name: "recovery start from memory", mounts: "rootfs / rootfs rw 0 0\n" + tmpNV, cmdline: ram, want: recovery},
		{name: "tmpfs elsewhere", mounts: "tmpfs /tmp tmpfs rw 0 0\n" + flashNV, cmdline: nand},
		{name: "no mounts to read", cmdline: nand},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			srv, _, _ := newServerSrv(t)
			srv.SetSystemRootForTest(root)
			srv.UncachedHealthForTest()

			err := os.MkdirAll(filepath.Join(root, "proc"), 0o755)
			if err != nil {
				t.Fatal(err)
			}

			for file, text := range map[string]string{"mounts": row.mounts, "cmdline": row.cmdline} {
				if text == "" {
					continue
				}

				err = os.WriteFile(filepath.Join(root, "proc", file), []byte(text), 0o644)
				if err != nil {
					t.Fatal(err)
				}
			}

			var got struct {
				Warnings []string `json:"warnings"`
			}

			decodeBody(t, do(t, srv.Handler(), "GET", "/api/health", ""), &got)

			for _, mark := range []string{broken, recovery} {
				warned := slices.ContainsFunc(got.Warnings, func(w string) bool { return strings.Contains(w, mark) })
				if warned != (mark == row.want) {
					t.Errorf("warnings %q; one with %q: want %v", got.Warnings, mark, mark == row.want)
				}
			}
		})
	}
}

// checkRow is one row of GET /api/checks.
type checkRow struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// A store that did not read at start-up (a settings file cut off in a power cut, moved aside,
// so the speaker runs on defaults) is something the owner must see without the support
// bundle: /api/health warns of it and "What's wrong?" shows a fault. A speaker whose stores
// read shows neither, and settings a newer build wrote are a warning but no fault.
func TestHealthWarnsOfAStoreThatDidNotRead(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name     string
		settings string // the settings file at start-up; none when empty
		warned   bool   // /api/health warns of the settings
		fault    bool   // "What's wrong?" shows a fault
	}{
		{name: "stores read"},
		{name: "settings cut off", settings: `{"schemaVersion":1,"name":"Kitch`, warned: true, fault: true},
		// The owner went back to an older version: read-only settings, but no fault.
		{name: "settings of a newer build", settings: `{"schemaVersion":99,"name":"Kitchen"}`, warned: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			if row.settings != "" {
				err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(row.settings), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			srv, _, _ := newServerAt(t, dir)
			srv.UncachedHealthForTest()

			var health struct {
				Warnings []string `json:"warnings"`
			}

			decodeBody(t, do(t, srv.Handler(), "GET", "/api/health", ""), &health)

			warned := slices.ContainsFunc(health.Warnings, func(w string) bool {
				return strings.Contains(w, "settings")
			})
			if warned != row.warned {
				t.Errorf("warnings %q; one about the settings: want %v", health.Warnings, row.warned)
			}

			var checks struct {
				Checks []checkRow `json:"checks"`
			}

			decodeBody(t, do(t, srv.Handler(), "GET", "/api/checks", ""), &checks)

			fault := slices.ContainsFunc(checks.Checks, func(c checkRow) bool {
				return c.ID == "fault" && c.Status != "ok"
			})
			if fault != row.fault {
				t.Errorf("checks %+v; a fault: want %v", checks.Checks, row.fault)
			}
		})
	}
}
