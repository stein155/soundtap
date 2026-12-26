// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"
)

// dropAll gives conn a socket filter that takes no packet, so the kernel stops copying to
// it every UDP packet the speaker gets. Sending is not filtered.
func dropAll(conn syscall.Conn) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return fmt.Errorf("drop filter: %w", err)
	}

	// One instruction: return 0, keep no byte of the packet.
	filter := [1]unix.SockFilter{{Code: unix.BPF_RET | unix.BPF_K, K: 0}}
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}

	var setErr error

	err = raw.Control(func(fd uintptr) {
		setErr = unix.SetsockoptSockFprog(int(fd), unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &prog)
	})
	if err == nil {
		err = setErr
	}

	if err != nil {
		return fmt.Errorf("drop filter: %w", err)
	}

	return nil
}
