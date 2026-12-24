// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package childproc

import (
	"syscall"
	"unsafe"
)

// narrowAttempts asks for user and group 0 through the 16-bit calls, which only 32-bit ARM
// has beside the *32 ones and which nothing but this probe makes: Go and musl call the *32
// ones. Raw calls on this thread alone; under DenyRoot each is refused before it does a thing.
func narrowAttempts() []RootAttempt {
	group := [1]uint16{0}
	try := func(nr, a1, a2, a3 uintptr) error {
		_, _, errno := syscall.RawSyscall(nr, a1, a2, a3)
		if errno != 0 {
			return errno
		}

		return nil
	}

	return []RootAttempt{
		{"16-bit setuid(0)", try(syscall.SYS_SETUID, 0, 0, 0)},
		{"16-bit setreuid(0, 0)", try(syscall.SYS_SETREUID, 0, 0, 0)},
		{"16-bit setresuid(0, 0, 0)", try(syscall.SYS_SETRESUID, 0, 0, 0)},
		{"16-bit setfsuid(0)", try(syscall.SYS_SETFSUID, 0, 0, 0)},
		{"16-bit setgid(0)", try(syscall.SYS_SETGID, 0, 0, 0)},
		{"16-bit setregid(0, 0)", try(syscall.SYS_SETREGID, 0, 0, 0)},
		{"16-bit setresgid(0, 0, 0)", try(syscall.SYS_SETRESGID, 0, 0, 0)},
		{"16-bit setfsgid(0)", try(syscall.SYS_SETFSGID, 0, 0, 0)},
		{"16-bit setgroups([0])", try(syscall.SYS_SETGROUPS, 1, uintptr(unsafe.Pointer(&group[0])), 0)},
	}
}
