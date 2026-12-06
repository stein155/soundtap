// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package wifi

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Find pins pid when it is this instance of the daemon name: its command name or the program it
// was started as is name, and arg (its pid file or configuration) is one of its arguments, so a
// pid reused by another udhcpc (the wired one) is not taken for the Wi-Fi one. The process is
// pinned by a pidfd (pidfd_open), so the signals reach it and never a process that gets its pid
// after it ends; the checks run after the pidfd is open, and the process is confirmed alive
// after them, so they are about the pinned process too. Without a pidfd nothing is pinned, and
// Find fails rather than hand back a bare pid.
func (OS) Find(pid int, name, arg string) (Proc, error) { //nolint:ireturn // as Sys.Find, which a fake stands in for
	pidFD, err := unix.PidfdOpen(pid, 0)
	if errors.Is(err, unix.ESRCH) {
		return nil, os.ErrProcessDone
	}

	if err != nil {
		return nil, fmt.Errorf("pidfd_open %d: %w", pid, err)
	}

	proc := pidfd{fd: pidFD, pid: pid}
	dir := "/proc/" + strconv.Itoa(pid)
	comm, _ := os.ReadFile(dir + "/comm")
	cmdline, _ := os.ReadFile(dir + "/cmdline")
	argv := strings.Split(string(cmdline), "\x00")

	named := strings.TrimSpace(string(comm)) == name || filepath.Base(argv[0]) == name
	if !named || !slices.Contains(argv, arg) {
		proc.Release()

		return nil, fmt.Errorf("%d is not %s with %s: %w", pid, name, arg, errNotDaemon)
	}

	err = proc.Signal(0)
	if err != nil {
		proc.Release()

		return nil, err
	}

	return proc, nil
}

// pidfd is a process OS.Find pinned.
type pidfd struct{ fd, pid int }

func (p pidfd) Signal(sig syscall.Signal) error {
	err := unix.PidfdSendSignal(p.fd, sig, nil, 0)
	if errors.Is(err, unix.ESRCH) {
		return os.ErrProcessDone
	}

	if err != nil {
		return fmt.Errorf("signal %d: %w", p.pid, err)
	}

	return nil
}

func (p pidfd) Release() { _ = unix.Close(p.fd) }
