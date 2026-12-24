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

		denyRoot(log)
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

// denyRoot sees to it that soundtapd cannot make itself root again (ADR 0066): it keeps
// CAP_SETUID and CAP_SETGID to start the media daemons as their users, and with them alone
// code running inside it could call setuid(0) and own every file of root's. soundtap-root
// sets the seccomp filter that refuses that before it execs soundtapd; here soundtapd checks
// it is there, and tries itself when it is not. A kernel that refuses the filter does not
// stop the speaker: it runs without this wall and says so.
func denyRoot(log *slog.Logger) {
	if !childproc.HasCap(childproc.CapSetuid) && !childproc.HasCap(childproc.CapSetgid) {
		return // a development run: nothing to take root with
	}

	if childproc.Filtered() {
		log.Info("seccomp filter on: no call sets user or group 0")

		return
	}

	err := childproc.DenyRoot()
	if err != nil {
		log.Error("no seccomp filter: soundtapd could make itself root again", "err", err)

		return
	}

	log.Warn("seccomp filter set late: soundtapd was started without it")
}

// Exit codes of `soundtapd -deny-root-check`.
const (
	exitRootTaken  = 1
	exitNotChecked = 2
)

// denyRootCheck is `soundtapd -deny-root-check`, the hardware test's probe of the filter (ADR
// 0066). Started as `soundtap-root exec-soundtapd /opt/soundtap/soundtapd -deny-root-check`
// it is what the daemon is: soundtapd's user, its six capabilities and the filter
// soundtap-root sets before the exec. It asks for user and group 0 each way and prints the kernel's
// answers; 0 when every call was refused.
func denyRootCheck() int {
	if !childproc.HasCap(childproc.CapSetuid) || !childproc.HasCap(childproc.CapSetgid) {
		fmt.Println("not checked: without CAP_SETUID and CAP_SETGID the kernel refuses these calls anyway")

		return exitNotChecked
	}

	code := 0

	for _, attempt := range childproc.AttemptRoot() {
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

// rebootSystemContext is rebootSystem with BusyBox's reboot run within ctx.
func rebootSystemContext(ctx context.Context) error {
	logRebootMode(slog.Default(), rebootModeFile)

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
