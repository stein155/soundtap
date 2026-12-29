// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/stein155/soundtap/app/internal/bco"
	"github.com/stein155/soundtap/app/internal/childproc"
	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/identity"
	"github.com/stein155/soundtap/app/internal/rootd"
	"github.com/stein155/soundtap/app/oled"
)

// rootHelper is soundtap-root (ADR 0066), which init.d/soundtap starts beside soundtapd
// when soundtapd runs as its own user. nil when soundtapd does the work itself: a
// development run, a test, or an OS that starts it as root.
//
//nolint:gochecknoglobals // process-wide state: set once at start-up, read by every root-only step
var rootHelper *rootd.Client

// useRootHelper drops the ambient and inheritable capabilities soundtapd arrived with, so
// no child inherits them, refuses itself and every child user and group 0 (denyRoot), and
// points every root-only step at soundtap-root when init named it, names' hostname too. It
// runs before anything is started.
func useRootHelper(names *identity.NameFiles, log *slog.Logger) {
	if os.Geteuid() != 0 {
		err := childproc.ClearAmbient()
		if err != nil {
			log.Warn("ambient capabilities stay", "err", err)
		}

		err = childproc.ClearInheritable()
		if err != nil {
			log.Warn("inheritable capabilities stay", "err", err)
		}

		if childproc.HasCap(childproc.CapSetuid) || childproc.HasCap(childproc.CapSetgid) {
			rootFilterState = denyRoot(log, childproc.Filtered, childproc.DenyRoot)
		}
	}

	helper := rootd.FromEnv()
	if helper == nil || devMode.Load() {
		return
	}

	rootHelper = helper
	log.Info("root steps go through soundtap-root", "socket", helper.Path, "uid", os.Geteuid())

	flash.VerifyDir = rootd.MountDir
	hw.ExportGPIO = helper.ExportGPIO
	oled.ExportGPIO = helper.ExportGPIO
	bco.Power = func() (func(on bool) error, func(), error) { return helper.BCOPower, func() {}, nil }
	names.SetHostname = func(b []byte) error { return helper.SetHostname(string(b)) }
}

// rootFilter is how soundtapd found the seccomp filter that refuses user and group 0.
type rootFilter int

const (
	// filterNotNeeded: without CAP_SETUID and CAP_SETGID there is nothing to take root with.
	filterNotNeeded rootFilter = iota
	// filterBorn: soundtap-root set it before the exec, as it should.
	filterBorn
	// filterLate: soundtapd was started without it and set it itself.
	filterLate
	// filterMissing: the kernel refused it.
	filterMissing
)

// rootFilterState is denyRoot's outcome, for `soundtapd -deny-root-check`.
//
//nolint:gochecknoglobals // process-wide state: set once at start-up
var rootFilterState rootFilter

// problemRootFilter is the subject of the filter's line in /api/health.
const problemRootFilter = "root-filter"

// denyRoot sees to it that soundtapd cannot make itself root again (ADR 0066): it keeps
// CAP_SETUID and CAP_SETGID to start the media daemons as their users, and with them alone
// code running inside it could call setuid(0) and own every file of root's. soundtap-root
// sets the seccomp filter that refuses that before it execs soundtapd; here soundtapd checks
// it is there (filtered), and tries itself when it is not (install). A kernel that refuses
// the filter does not stop the speaker: it runs without this wall. Either fault is an
// /api/health warning, so a boot check sees it without a shell.
func denyRoot(log *slog.Logger, filtered func() bool, install func() error) rootFilter {
	if filtered() {
		log.Info("seccomp filter on: no call sets user or group 0")

		return filterBorn
	}

	err := install()
	if err != nil {
		log.Error("no seccomp filter: soundtapd could make itself root again", "err", err)
		problems.set(problemRootFilter, "no seccomp filter: soundtapd could make itself root again: "+err.Error())

		return filterMissing
	}

	log.Warn("seccomp filter set late: soundtapd was started without it")
	problems.set(problemRootFilter, "seccomp filter set late: soundtapd was started without it")

	return filterLate
}

// Exit codes of `soundtapd -deny-root-check`.
const (
	exitRootTaken  = 1
	exitNotChecked = 2
	exitNotBorn    = 3
)

// runDenyRootCheck is denyRootCheck of this process.
func runDenyRootCheck() int { return denyRootCheck(rootFilterState, childproc.AttemptRoot) }

// denyRootCheck is `soundtapd -deny-root-check`, the hardware test's probe of the filter (ADR
// 0066). Started as `soundtap-root exec-soundtapd PATH -deny-root-check` it is what the
// daemon is: soundtapd's user, its six capabilities and the filter soundtap-root sets before
// the exec. It says whether it was started with the filter, asks for user and group 0 each
// way and prints the kernel's answers; 0 when it was and every call was refused.
func denyRootCheck(state rootFilter, attempts func() []childproc.RootAttempt) int {
	if state == filterNotNeeded {
		fmt.Println("not checked: without CAP_SETUID and CAP_SETGID the kernel refuses these calls anyway")

		return exitNotChecked
	}

	code := 0

	if state == filterBorn {
		fmt.Println("filter: set before the exec")
	} else {
		fmt.Println("filter: NOT set before the exec; soundtap-root is older than this soundtapd or the kernel refused")

		code = exitNotBorn
	}

	for _, attempt := range attempts() {
		if errors.Is(attempt.Err, syscall.EPERM) {
			fmt.Println(attempt.Call+":", "refused")

			continue
		}

		fmt.Println(attempt.Call+":", "NOT refused:", attempt.Err)

		code = exitRootTaken
	}

	return code
}

// rebootSystem reboots the speaker: through soundtap-root, or BusyBox's reboot as root.
func rebootSystem() error {
	return rebootSystemContext(context.Background())
}

// rebootModeFile is the kernel's reboot mode: warm, as init.d/soundtap's set_reboot_mode sets
// it (ADR 0010), or the kernel's cold default before init ran.
const rebootModeFile = "/sys/kernel/reboot/mode"

// logRebootMode logs the reboot mode in path just before a reboot, so the boot's saved log
// says which reset this reboot asked for (ADR 0052); the next boot's boot.resetCause says
// which reset came.
func logRebootMode(log *slog.Logger, path string) {
	b, err := os.ReadFile(path)
	mode := strings.TrimSpace(string(b))

	if err != nil || mode == "" {
		mode = "unknown"
	}

	log.Info("rebooting", "rebootMode", mode)
}

// rebootSystemContext is rebootSystem with BusyBox's reboot run within ctx. Every reboot
// soundtapd asks for comes through here.
func rebootSystemContext(ctx context.Context) error {
	logRebootMode(slog.Default(), rebootModeFile)

	if show := rebootScreen.Load(); show != nil {
		(*show)()
	}

	if rootHelper != nil {
		err := rootHelper.Reboot()
		if err != nil {
			return fmt.Errorf("reboot through soundtap-root: %w", err)
		}

		return nil
	}

	err := exec.CommandContext(ctx, "reboot").Run()
	if err != nil {
		return fmt.Errorf("reboot: %w", err)
	}

	return nil
}

// runBTCtlVerb runs bt-ctl.sh verb within ctx: through soundtap-root, which as root reads
// BlueZ's pairing files the way stock's list did, or here. A non-zero exit is an error
// that has ExitCode.
func runBTCtlVerb(ctx context.Context, verb string) error {
	if rootHelper != nil {
		err := rootHelper.BTCtl(verb)
		if err != nil {
			return fmt.Errorf("bt-ctl %s through soundtap-root: %w", verb, err)
		}

		return nil
	}

	err := exec.CommandContext(ctx, "sh", btCtl, verb).Run()
	if err != nil {
		return fmt.Errorf("bt-ctl %s: %w", verb, err)
	}

	return nil
}

// exitCode is the exit status err carries, or -1.
func exitCode(err error) int {
	var e interface{ ExitCode() int }
	if errors.As(err, &e) {
		return e.ExitCode()
	}

	return -1
}

// mayChown reports whether this process can hand files to another user: root can,
// soundtapd's own user cannot, and init.d/soundtap hands the media daemons their trees.
func mayChown() bool { return os.Geteuid() == 0 }
