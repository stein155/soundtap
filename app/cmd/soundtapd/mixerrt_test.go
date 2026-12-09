// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// Without RLIMIT_RTPRIO the Mixer runs on at normal priority: one warning per run, not per pump start.
//
//nolint:paralleltest // swaps package state
func TestRaiseMixerThreadFallsBackAndWarnsOnce(t *testing.T) {
	orig := setFIFO

	t.Cleanup(func() { setFIFO, mixerRTWarn = orig, sync.Once{} })

	var calls []int

	setFIFO = func(pid int, prio uint32) error {
		calls = append(calls, pid, int(prio))

		return syscall.EPERM
	}

	mixerRTWarn = sync.Once{}

	var out bytes.Buffer

	log := slog.New(slog.NewTextHandler(&out, nil))
	raiseMixerThread(log)
	raiseMixerThread(log)

	if len(calls) != 4 || calls[1] != mixerRTPriority || calls[3] != mixerRTPriority {
		t.Fatalf("calls = %v, want two tries at %d", calls, mixerRTPriority)
	}

	if n := strings.Count(out.String(), "mixer thread stays at normal priority"); n != 1 {
		t.Fatalf("%d warnings, want 1:\n%s", n, out.String())
	}

	if strings.Contains(out.String(), "real-time") {
		t.Fatalf("logged real-time after EPERM:\n%s", out.String())
	}
}
