// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package btout

import "golang.org/x/sys/unix"

// pipeSize is the capacity of the pipe at fd.
func pipeSize(fd int) (int, error) {
	return unix.FcntlInt(uintptr(fd), unix.F_GETPIPE_SZ, 0) //nolint:wrapcheck // the caller only checks for one
}

// pipeHolds is how many bytes wait in the pipe at fd (FIONREAD).
func pipeHolds(fd int) (int, error) {
	return unix.IoctlGetInt(fd, unix.TIOCINQ) //nolint:wrapcheck // the caller only checks for one
}
