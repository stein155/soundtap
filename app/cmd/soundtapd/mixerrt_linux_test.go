// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package main

import (
	"errors"
	"runtime"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/stein155/soundtap/app/internal/childproc"
)

// Without RLIMIT_RTPRIO, as soundtapd's user without the init script's ulimit, schedFIFO is
// refused, and the Mixer falls back.
//
//nolint:paralleltest // lowers the process's RLIMIT_RTPRIO
func TestSchedFIFORefusedWithoutRTPrio(t *testing.T) {
	if childproc.HasCap(unix.CAP_SYS_NICE) {
		t.Skip("CAP_SYS_NICE allows any real-time priority")
	}

	var old unix.Rlimit

	err := unix.Getrlimit(unix.RLIMIT_RTPRIO, &old)
	if err != nil {
		t.Fatal(err)
	}

	err = unix.Setrlimit(unix.RLIMIT_RTPRIO, &unix.Rlimit{Cur: 0, Max: old.Max})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = unix.Setrlimit(unix.RLIMIT_RTPRIO, &old) })

	runtime.LockOSThread()

	defer runtime.UnlockOSThread()

	err = schedFIFO(threadID(), mixerRTPriority)
	if !errors.Is(err, syscall.EPERM) {
		t.Fatalf("schedFIFO = %v, want EPERM", err)
	}
}
