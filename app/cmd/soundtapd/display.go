// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"encoding/base64"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/display"
	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/panel"
	"github.com/stein155/soundtap/app/internal/wifi"
	"github.com/stein155/soundtap/app/oled"
)

// frontPanel is the ST20 panel while the speaker is on: the keys tell it what they do,
// and it shows the calls to the paired phones bt_follow.go makes.
//
//nolint:gochecknoglobals // process-wide state: the keys, the display drivers and Bluetooth share the one panel
var frontPanel = newFrontPanel()

func newFrontPanel() *panel.Panel {
	p := panel.New(holdToStore)
	p.Calling = btReconnecting.Load

	return p
}

// newDisplay opens the front panel's display, which shows the reboots too.
func newDisplay(ctx context.Context, standby func() bool, log *slog.Logger) *display.Manager {
	disp := display.New(ctx, displayPath(), func(context.Context) bool { return standby() },
		log.With("comp", "display"))
	showRebootsOn(disp)

	return disp
}

// rebootScreen puts the reboot's frame on the front panel; nil until showRebootsOn.
//
//nolint:gochecknoglobals // process-wide state: every reboot goes through rebootSystemContext
var rebootScreen atomic.Pointer[func()]

// showRebootsOn has every reboot soundtapd asks for show on disp (panel.ShowReboot).
func showRebootsOn(disp *display.Manager) {
	show := func() { panel.ShowReboot(disp) }
	rebootScreen.Store(&show)
}

// startBootScreen starts here rather than with the other panel drivers: its whole job is
// the window before those exist, and it must also run with -no-audio.
func startBootScreen(
	ctx context.Context, disp *display.Manager, amp *ampControl, wifiConf string, log *slog.Logger,
) {
	goSafe("bootScreen", func() {
		panel.RunBootScreen(ctx, disp, panel.BootStatus{
			Up:      daemonUp.Load,
			Link:    func() hw.Link { return hw.ReadLink(func() bool { return outboundIP() != "" }) },
			Update:  updatePercent,
			NetCard: bcoUpdating,
			Faulted: amp.faulted,
			Network: networkName(wifiConf),
			Quiet:   bootNetQuiet.Store,
			Setup:   setupChord,
		}, log.With("comp", "oled-boot"))
	})
}

// setupChordAt is when the setup chord was used, in Unix nanoseconds; 0 for never. setupLeaving
// says it closed the AP to go back to the saved network, not opened it.
//
//nolint:gochecknoglobals // process-wide state: the chord sets them, the boot screen reads them
var (
	setupChordAt atomic.Int64
	setupLeaving atomic.Bool
)

// noteSetupChord records the setup chord for the boot screen.
func noteSetupChord(leaving bool) {
	setupLeaving.Store(leaving)
	setupChordAt.Store(time.Now().UnixNano())
}

// setupChord is how long ago the setup chord was used, or -1 once panel.SetupOpening has
// passed or it never was.
func setupChord() (time.Duration, bool) {
	at := setupChordAt.Load()
	if at == 0 {
		return -1, false
	}

	since := time.Since(time.Unix(0, at))
	if since > panel.SetupOpening {
		return -1, false
	}

	return since, setupLeaving.Load()
}

// networkName is the name of the network wifi.conf at path holds, for the panel's
// connecting screen: "" when there is none. Only the name: the passphrase stays in the file.
func networkName(path string) func() string {
	return func() string {
		raw, err := os.ReadFile(path)
		if err != nil {
			return ""
		}

		name, err := base64.StdEncoding.DecodeString(wifi.ParseConf(raw).SSIDB64)
		if err != nil {
			return ""
		}

		return string(name)
	}
}

// updatePercent is how far an install is, or -1 when none runs.
func updatePercent() int {
	if !firmwareActive.Load() {
		return -1
	}

	return int(firmwareProgress.Load())
}

func displayPath() string {
	if devMode.Load() {
		return "" // the host's own framebuffer is not a speaker's panel
	}

	if board.OLED != "" && oled.Available(board.OLED) {
		return board.OLED
	}

	if boardErr != nil {
		return "" // an unidentified board gets no panel either (refuseUnknownHardware)
	}

	return "/dev/fb0"
}
