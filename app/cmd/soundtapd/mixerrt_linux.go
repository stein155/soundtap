// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// schedFIFO puts the thread or process pid in SCHED_FIFO at prio. As soundtapd's user it
// works only up to RLIMIT_RTPRIO, which init.d/soundtap sets for soundtapd alone. Reset on
// fork: what the thread starts (aplay, on a sink open) begins at normal priority.
func schedFIFO(pid int, prio uint32) error {
	attr := unix.SchedAttr{
		Size: unix.SizeofSchedAttr, Policy: unix.SCHED_FIFO, Flags: unix.SCHED_FLAG_RESET_ON_FORK,
		Nice: 0, Priority: prio, Runtime: 0, Deadline: 0, Period: 0, Util_min: 0, Util_max: 0,
	}

	err := unix.SchedSetAttr(pid, &attr, 0)
	if err != nil {
		return fmt.Errorf("sched_setattr SCHED_FIFO %d: %w", prio, err)
	}

	return nil
}

// threadID is the calling thread's id.
func threadID() int { return unix.Gettid() }
