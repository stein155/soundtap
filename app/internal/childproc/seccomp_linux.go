// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package childproc

import (
	"cmp"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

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

// idCalls is how many calls set a user id, a group id or the group list.
const idCalls = 9

// archCalls is one architecture's numbers for those calls, in the order of the names in
// idTables: wide for the calls that take 32-bit ids, narrow for the 16-bit ones beside them
// where the architecture has both (32-bit ARM, where the wide ones are named *32).
type archCalls struct {
	arch   uint32
	wide   [idCalls]uint32
	narrow *[idCalls]uint32
}

// idTables are the calls per GOARCH: the speaker's (arm), and the three the tests and a
// development run meet. The numbers are the kernel's and never change; the test reads them
// against x/sys's generated tables.
func idTables() map[string]idTable {
	names := [idCalls]idCall{
		{name: "setuid", rule: refuseZero, ids: oneID},
		{name: "setgid", rule: refuseZero, ids: oneID},
		{name: "setreuid", rule: refuseZero, ids: twoIDs},
		{name: "setregid", rule: refuseZero, ids: twoIDs},
		{name: "setgroups", rule: refuseList},
		{name: "setresuid", rule: refuseZero, ids: threeIDs},
		{name: "setresgid", rule: refuseZero, ids: threeIDs},
		{name: "setfsuid", rule: refuseZero, ids: oneID},
		{name: "setfsgid", rule: refuseZero, ids: oneID},
	}
	// 32-bit ARM took its numbers for these calls from 32-bit x86, which the tests of a
	// 386 build run on.
	wide32 := [idCalls]uint32{213, 214, 203, 204, 206, 208, 210, 215, 216}
	narrow16 := [idCalls]uint32{23, 46, 70, 71, 81, 164, 170, 138, 139}
	arches := map[string]archCalls{
		"arm":   {arch: unix.AUDIT_ARCH_ARM, wide: wide32, narrow: &narrow16},
		"386":   {arch: unix.AUDIT_ARCH_I386, wide: wide32, narrow: &narrow16},
		"amd64": {arch: unix.AUDIT_ARCH_X86_64, wide: [idCalls]uint32{105, 106, 113, 114, 116, 117, 119, 122, 123}},
		"arm64": {arch: unix.AUDIT_ARCH_AARCH64, wide: [idCalls]uint32{146, 144, 145, 143, 159, 147, 149, 151, 152}},
	}
	tables := make(map[string]idTable, len(arches))

	for goarch, numbers := range arches {
		table := idTable{arch: numbers.arch}

		for i, call := range names {
			call.nr = numbers.wide[i]

			if numbers.narrow != nil {
				table.calls = append(table.calls, idCall{name: call.name, nr: numbers.narrow[i], rule: refuseCall})
				call.name += "32"
			}

			table.calls = append(table.calls, call)
		}

		tables[goarch] = table
	}

	return tables
}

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

	opLoad   = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
	opJumpEq = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
	opJumpGE = unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K
	opReturn = unix.BPF_RET | unix.BPF_K
	skipOne  = 1
)

func load(offset uint32) unix.SockFilter { return unix.SockFilter{Code: opLoad, K: offset} }

func ret(verdict uint32) unix.SockFilter { return unix.SockFilter{Code: opReturn, K: verdict} }

// ifNot skips the next skip instructions unless the loaded word is value.
func ifNot(value uint32, skip uint8) unix.SockFilter {
	return unix.SockFilter{Code: opJumpEq, Jt: 0, Jf: skip, K: value}
}

func arg(n uint8) uint32 { return seccompArgs + seccompArgSize*uint32(n) }

// chunkCalls is how many calls share one range check in the filter.
const chunkCalls = 4

// denyRootProgram is the seccomp filter (classic BPF) for table. A call that came through
// another architecture's table kills the process: its numbers mean other calls, and the
// speaker's kernel has no second table. The speaker's kernel has no BPF JIT and walks this
// for every system call soundtapd and its children make, so a call that sets no id leaves
// early: above the highest number in the table after two comparisons (x32's numbers are up
// there too, and are refused), below the lowest after three. Between them the calls stand in
// ascending order in chunks, each behind one comparison that skips it; within a chunk one
// block per call, each ending in a verdict, so the number stays loaded for the next block.
// Whatever no block names is allowed.
func denyRootProgram(table idTable) []unix.SockFilter {
	calls := slices.Clone(table.calls)
	slices.SortFunc(calls, func(a, b idCall) int { return cmp.Compare(a.nr, b.nr) })

	lowest, highest := calls[0].nr, calls[len(calls)-1].nr

	const (
		toLowCheck = 3
		toRefuse   = 1
	)

	prog := []unix.SockFilter{
		load(seccompArch),
		{Code: opJumpEq, Jt: skipOne, Jf: 0, K: table.arch},
		ret(unix.SECCOMP_RET_KILL_PROCESS),
		load(seccompNr),
		{Code: opJumpGE, Jt: 0, Jf: toLowCheck, K: highest + 1},
		{Code: opJumpGE, Jt: toRefuse, Jf: 0, K: x32Bit},
		ret(retAllow),
		ret(retEPERM),
		{Code: opJumpGE, Jt: skipOne, Jf: 0, K: lowest},
		ret(retAllow),
	}

	for chunk := range slices.Chunk(calls, chunkCalls) {
		var body []unix.SockFilter

		for _, call := range chunk {
			block := call.block()
			//nolint:gosec // G115: a block is at most ten instructions
			body = append(body, ifNot(call.nr, uint8(len(block))))
			body = append(body, block...)
		}

		// A number below the next chunk's that no block here names is no call in the table.
		body = append(body, ret(retAllow))
		//nolint:gosec // G115: a chunk is at most 45 instructions
		skip := unix.SockFilter{Code: opJumpGE, Jt: uint8(len(body)), Jf: 0, K: chunk[len(chunk)-1].nr + 1}
		prog = append(prog, skip)
		prog = append(prog, body...)
	}

	return append(prog, ret(retAllow))
}

// seccompFilter is the mode prctl(PR_GET_SECCOMP) reports for a thread under a filter.
const seccompFilter = 2

// Filtered reports whether this thread runs under a seccomp filter: DenyRoot's, on the
// speaker, where nothing else installs one.
func Filtered() bool {
	mode, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, unix.PR_GET_SECCOMP, 0, 0, 0, 0, 0)

	return errno == 0 && mode == seccompFilter
}

// RootAttempt is one call that asks for user or group 0, and the kernel's answer.
type RootAttempt struct {
	Call string
	Err  error
}

// AttemptRoot asks for user 0 and group 0 each way a caller can, the 16-bit calls of 32-bit
// ARM included, and returns the kernel's answers: EPERM each under DenyRoot. It is the probe
// of the hardware test and of the tests here. An answer of nil means this process has just
// taken root; it must end.
func AttemptRoot() []RootAttempt {
	return append(narrowAttempts(), []RootAttempt{
		{"setuid(0)", syscall.Setuid(0)},
		{"setreuid(-1, 0)", syscall.Setreuid(-1, 0)},
		{"setresuid(0, 0, 0)", syscall.Setresuid(0, 0, 0)},
		{"setfsuid(0)", unix.Setfsuid(0)},
		{"setgid(0)", syscall.Setgid(0)},
		{"setregid(-1, 0)", syscall.Setregid(-1, 0)},
		{"setresgid(0, 0, 0)", syscall.Setresgid(0, 0, 0)},
		{"setfsgid(0)", unix.Setfsgid(0)},
		{"setgroups([0])", syscall.Setgroups([]int{0})},
	}...)
}

// block is what the filter does once it has found the call's number: a verdict on every path.
func (c idCall) block() []unix.SockFilter {
	if c.rule == refuseZero {
		var block []unix.SockFilter

		for n := range c.ids {
			block = append(block, load(arg(n)), ifNot(0, skipOne), ret(retEPERM))
		}

		return append(block, ret(retAllow))
	}

	if c.rule == refuseList {
		return []unix.SockFilter{load(arg(0)), ifNot(0, skipOne), ret(retAllow), ret(retEPERM)}
	}

	// refuseCall, and any rule this filter does not know.
	return []unix.SockFilter{ret(retEPERM)}
}

var (
	errNoIDTable     = errors.New("no system call table for this architecture")
	errThreadOutside = errors.New("a thread did not take the seccomp filter")
)

// DenyRoot installs a seccomp filter on every thread of this process, for good and for
// everything it starts: no call can set a user or group id to 0 any more, nor fill the group
// list, so a process that holds CAP_SETUID and CAP_SETGID to start others as their users
// cannot make itself root again (ADR 0066). It sets no_new_privs, which an unprivileged
// process needs to install a filter: an exec no longer honours a set-id bit or a file
// capability, and nothing the speaker runs has either.
func DenyRoot() error {
	table, ok := idTables()[runtime.GOARCH]
	if !ok {
		return fmt.Errorf("%w: %s", errNoIDTable, runtime.GOARCH)
	}

	prog := denyRootProgram(table)
	//nolint:gosec // G115: under two hundred instructions
	fprog := unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}

	// Both calls on one thread: the filter is copied, with no_new_privs, from the thread
	// that asks (SECCOMP_FILTER_FLAG_TSYNC) to all the others, or to none.
	runtime.LockOSThread()

	defer runtime.UnlockOSThread()

	_, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0, 0)
	if errno != 0 {
		return fmt.Errorf("set no_new_privs: %w", errno)
	}

	outside, _, errno := syscall.RawSyscall(unix.SYS_SECCOMP,
		unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&fprog)))
	if errno != 0 {
		return fmt.Errorf("install the seccomp filter: %w", errno)
	}

	if outside != 0 {
		return fmt.Errorf("%w: thread %d", errThreadOutside, outside)
	}

	return nil
}
