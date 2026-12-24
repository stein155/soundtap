// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package childproc

import "golang.org/x/sys/unix"

// idRule is what the filter does with one system call that sets a user id, a group id or
// the group list.
type idRule uint8

const (
	// refuseCall refuses the call whatever it asks: the 16-bit calls of 32-bit ARM, which the
	// kernel reads only the low 16 bits of and no program on the speaker uses (Go and musl
	// call the *32 ones).
	refuseCall idRule = iota
	// refuseZero refuses the call when one of its ids is 0.
	refuseZero
	// refuseList refuses setgroups with any list but the empty one. A filter sees the list's
	// length, not what is in it, and an empty list is all RunAs asks for.
	refuseList
)

// idCall is one such call: its name and number in the kernel's table, its rule, and for
// refuseZero how many of its leading arguments are ids.
type idCall struct {
	name string
	nr   uint32
	rule idRule
	ids  uint8
}

// idTable is the calls of one architecture and the name seccomp knows its call table by.
type idTable struct {
	arch  uint32
	calls []idCall
}

// One, two or three ids: set*id, setre*id and setres*id.
const (
	oneID    = 1
	twoIDs   = 2
	threeIDs = 3
)

// idTables are the calls per GOARCH. Not written yet.
func idTables() map[string]idTable { return nil }

// Where the filter reads in the kernel's struct seccomp_data: the call's number, the call
// table it came through, and six 64-bit arguments. Every architecture above is little
// endian, so an argument's low 32 bits, all the kernel reads of an id, come first.
const (
	seccompNr       = 0
	seccompArch     = 4
	seccompArgs     = 16
	seccompArgSize  = 8
	seccompDataSize = 64
)

const (
	// x32Bit marks x86-64's second call table (x32), which shares the architecture's name
	// and has its own numbers. No other architecture has numbers this high.
	x32Bit = 0x40000000

	retAllow = unix.SECCOMP_RET_ALLOW
	retEPERM = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)

	opLoad    = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
	opJumpEq  = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
	opJumpGE  = unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K
	opReturn  = unix.BPF_RET | unix.BPF_K
	skipOne   = 1
	perID     = 3 // load, compare, refuse
	listBlock = 4 // load, compare, refuse, allow
)

// denyRootProgram is the seccomp filter for table. Not written yet.
func denyRootProgram(idTable) []unix.SockFilter { return nil }

// DenyRoot will keep this process and what it starts from taking user or group 0 (ADR 0066).
// Not written yet.
func DenyRoot() error { return nil }
