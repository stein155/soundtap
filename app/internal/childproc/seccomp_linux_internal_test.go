// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package childproc

import (
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

const (
	filterAllow = unix.SECCOMP_RET_ALLOW
	filterDeny  = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)
	filterKill  = unix.SECCOMP_RET_KILL_PROCESS
	// someID is a user or group id that is not root's.
	someID = 1000
	// noChange is the -1 setreuid and setresuid take for "leave this id".
	noChange = 0xFFFFFFFF
	// highWordOnly is 0 in the 32 bits the kernel reads an id from.
	highWordOnly = 1 << 32
)

// kernelCalls reads the names and numbers of every call that sets a user id, a group id or
// the group list from x/sys's table for arch, which is generated from the kernel's headers.
func kernelCalls(t *testing.T, arch string) map[string]uint32 {
	t.Helper()

	source, err := os.ReadFile("../../vendor/golang.org/x/sys/unix/zsysnum_linux_" + arch + ".go")
	if err != nil {
		t.Fatal(err)
	}

	calls := map[string]uint32{}
	line := regexp.MustCompile(`(?m)^\s*SYS_(SET(?:RE|RES|FS)?[UG]ID(?:32)?|SETGROUPS(?:32)?)\s*=\s*(\d+)\b`)

	for _, match := range line.FindAllStringSubmatch(string(source), -1) {
		nr, err := strconv.ParseUint(match[2], 10, 32)
		if err != nil {
			t.Fatal(err)
		}

		calls[strings.ToLower(match[1])] = uint32(nr)
	}

	return calls
}

// wantRule is how the filter must treat the call name where its ids are 32 bits wide.
func wantRule(name string) (idRule, uint8) {
	switch strings.TrimSuffix(name, "32") {
	case "setgroups":
		return refuseList, 0
	case "setreuid", "setregid":
		return refuseZero, twoIDs
	case "setresuid", "setresgid":
		return refuseZero, threeIDs
	default:
		return refuseZero, oneID
	}
}

// The filter's table names every call of the kernel's own list that sets a user id, a group
// id or the group list, by the kernel's number, on the speaker's architecture and on the three
// the tests and a development run use.
func TestIDTablesNameEveryCallThatSetsAnID(t *testing.T) {
	t.Parallel()

	arches := map[string]uint32{
		"arm":   unix.AUDIT_ARCH_ARM,
		"386":   unix.AUDIT_ARCH_I386,
		"amd64": unix.AUDIT_ARCH_X86_64,
		"arm64": unix.AUDIT_ARCH_AARCH64,
	}

	for arch, audit := range arches {
		table, ok := idTables()[arch]
		if !ok {
			t.Errorf("%s: no table", arch)

			continue
		}

		if table.arch != audit {
			t.Errorf("%s: audit architecture %#x, want %#x", arch, table.arch, audit)
		}

		checkTable(t, arch, table.calls, kernelCalls(t, arch))
	}
}

func checkTable(t *testing.T, arch string, calls []idCall, kernel map[string]uint32) {
	t.Helper()

	_, wide := kernel["setuid32"]

	if len(calls) != len(kernel) {
		t.Errorf("%s: %d calls in the table, the kernel has %d", arch, len(calls), len(kernel))
	}

	for _, call := range calls {
		nr, known := kernel[call.name]
		if !known || nr != call.nr {
			t.Errorf("%s: %s is %d in the table, %d in the kernel's (known: %v)", arch, call.name, call.nr, nr, known)
		}

		rule, count := wantRule(call.name)
		if wide && !strings.HasSuffix(call.name, "32") {
			// Beside the *32 calls the old names take 16-bit ids, which no program on the
			// speaker uses: refused whole.
			rule, count = refuseCall, 0
		}

		if call.rule != rule || call.ids != count {
			t.Errorf("%s: %s has rule %d over %d ids, want %d over %d",
				arch, call.name, call.rule, call.ids, rule, count)
		}

		delete(kernel, call.name)
	}

	for name := range kernel {
		t.Errorf("%s: %s is not in the table", arch, name)
	}
}

// runFilter is the kernel's verdict of prog on one system call: classic BPF over the
// little-endian seccomp_data, for the four instructions the filter is made of.
func runFilter(t *testing.T, prog []unix.SockFilter, arch, nr uint32, args [6]uint64) uint32 {
	t.Helper()

	verdict, _ := runFilterSteps(t, prog, arch, nr, args)

	return verdict
}

// runFilterSteps is runFilter with the number of instructions the kernel ran.
func runFilterSteps(t *testing.T, prog []unix.SockFilter, arch, nr uint32, args [6]uint64) (uint32, int) {
	t.Helper()

	data := make([]byte, seccompDataSize)
	binary.LittleEndian.PutUint32(data[seccompNr:], nr)
	binary.LittleEndian.PutUint32(data[seccompArch:], arch)

	for i, arg := range args {
		binary.LittleEndian.PutUint64(data[seccompArgs+seccompArgSize*i:], arg)
	}

	var acc uint32

	ran := 0

	for step := 0; step < len(prog); step++ {
		ins := prog[step]
		ran++

		switch ins.Code {
		case opLoad:
			acc = binary.LittleEndian.Uint32(data[ins.K:])
		case opJumpEq, opJumpGE:
			taken := acc == ins.K
			if ins.Code == opJumpGE {
				taken = acc >= ins.K
			}

			if taken {
				step += int(ins.Jt)
			} else {
				step += int(ins.Jf)
			}
		case opReturn:
			return ins.K, ran
		default:
			t.Fatalf("instruction %d: code %#x is not one the filter may use", step, ins.Code)
		}
	}

	t.Fatal("the filter ran off its end")

	return 0, ran
}

// ids are six arguments that are all an ordinary id, with the one at zeroed set to value.
func ids(zeroed int, value uint64) [6]uint64 {
	args := [6]uint64{someID, someID, someID, someID, someID, someID}
	if zeroed >= 0 {
		args[zeroed] = value
	}

	return args
}

// On every architecture the filter refuses id 0 in each id argument of each call, also when
// only the 32 bits the kernel reads are 0, lets every other id and "no change" through,
// refuses the 16-bit calls and any group list that is not empty, leaves other calls alone,
// refuses the x32 numbers and kills a call made through another architecture's table.
func TestDenyRootProgram(t *testing.T) {
	t.Parallel()

	for arch, table := range idTables() {
		prog := denyRootProgram(table)
		verdict := func(nr uint32, args [6]uint64) uint32 { return runFilter(t, prog, table.arch, nr, args) }

		if got := verdict(1, ids(0, 0)); got != filterAllow {
			t.Errorf("%s: a call that sets no id: %#x", arch, got)
		}

		if got := verdict(x32Bit|1, ids(-1, 0)); got != filterDeny {
			t.Errorf("%s: an x32 call number: %#x", arch, got)
		}

		if got := runFilter(t, prog, table.arch^1, 1, ids(-1, 0)); got != filterKill {
			t.Errorf("%s: a call through another architecture's table: %#x", arch, got)
		}

		for _, call := range table.calls {
			checkCall(t, arch, call, verdict)
		}
	}
}

// The kernel walks the filter for every system call, with no JIT on the speaker: a call that
// is not in the table is allowed whatever its number, in six instructions when it lies
// outside the table's range (read, write, futex, epoll), and inside it past one comparison for
// each chunk and one for each call of a single chunk.
func TestDenyRootProgramLetsOtherCallsLeaveEarly(t *testing.T) {
	t.Parallel()

	const (
		outside = 6
		beyond  = 64
	)

	for arch, table := range idTables() {
		prog := denyRootProgram(table)
		// The range checks, one comparison per chunk, a chunk's calls and the verdict.
		inside := outside - 1 + (len(table.calls)+chunkCalls-1)/chunkCalls + chunkCalls + 1
		inTable := map[uint32]bool{}
		lowest, highest := ^uint32(0), uint32(0)

		for _, call := range table.calls {
			inTable[call.nr] = true
			lowest, highest = min(lowest, call.nr), max(highest, call.nr)
		}

		for number := range highest + beyond {
			if inTable[number] {
				continue
			}

			got, ran := runFilterSteps(t, prog, table.arch, number, ids(0, 0))
			if got != filterAllow {
				t.Errorf("%s: call %d, which sets no id: %#x", arch, number, got)
			}

			limit := inside
			if number < lowest || number > highest {
				limit = outside
			}

			if ran > limit {
				t.Errorf("%s: call %d took %d instructions, want at most %d", arch, number, ran, limit)
			}
		}
	}
}

func checkCall(t *testing.T, arch string, call idCall, verdict func(uint32, [6]uint64) uint32) {
	t.Helper()

	switch call.rule {
	case refuseCall:
		if got := verdict(call.nr, ids(-1, 0)); got != filterDeny {
			t.Errorf("%s: %s: %#x, want it refused", arch, call.name, got)
		}
	case refuseList:
		if got := verdict(call.nr, ids(0, 0)); got != filterAllow {
			t.Errorf("%s: %s with an empty list: %#x", arch, call.name, got)
		}

		if got := verdict(call.nr, ids(0, 1)); got != filterDeny {
			t.Errorf("%s: %s with one group: %#x, want it refused", arch, call.name, got)
		}
	case refuseZero:
		checkRefuseZero(t, arch, call, verdict)
	default:
		t.Errorf("%s: %s has unknown rule %d", arch, call.name, call.rule)
	}
}

func checkRefuseZero(t *testing.T, arch string, call idCall, verdict func(uint32, [6]uint64) uint32) {
	t.Helper()

	if got := verdict(call.nr, ids(-1, 0)); got != filterAllow {
		t.Errorf("%s: %s to an ordinary id: %#x", arch, call.name, got)
	}

	for arg := range int(call.ids) {
		if got := verdict(call.nr, ids(arg, 0)); got != filterDeny {
			t.Errorf("%s: %s with id 0 in argument %d: %#x, want it refused", arch, call.name, arg, got)
		}

		if got := verdict(call.nr, ids(arg, highWordOnly)); got != filterDeny {
			t.Errorf("%s: %s with 0 in the low word of argument %d: %#x, want it refused", arch, call.name, arg, got)
		}

		if got := verdict(call.nr, ids(arg, noChange)); got != filterAllow {
			t.Errorf("%s: %s with -1 in argument %d: %#x", arch, call.name, arg, got)
		}
	}

	if got := verdict(call.nr, ids(int(call.ids), 0)); got != filterAllow {
		t.Errorf("%s: %s with 0 behind its ids: %#x", arch, call.name, got)
	}
}

// skipOrFail skips a test this host cannot run: no root, no seccomp, or a test binary that
// links cgo, where Go refuses the calls that reach every thread. Under CHILDPROC_MUST_RUN=1,
// which `make test-go` sets for its run of this package without cgo and as root, the same
// is a failure, so a change to that run cannot drop these tests in silence.
func skipOrFail(t *testing.T, why ...any) {
	t.Helper()

	if os.Getenv("CHILDPROC_MUST_RUN") == "1" {
		t.Fatal(append([]any{"CHILDPROC_MUST_RUN is set and this did not run: "}, why...)...)
	}

	t.Skip(why...)
}

// skipOn64BitKernel skips a test whose filtered child starts the host's own programs when
// this test binary is 32-bit code on a 64-bit kernel (the 386 run): those programs are
// 64-bit, and the filter kills a call made under another architecture than its own.
func skipOn64BitKernel(t *testing.T) {
	t.Helper()

	var name unix.Utsname

	err := unix.Uname(&name)
	if err != nil {
		t.Fatal(err)
	}

	if runtime.GOARCH == "386" && strings.HasPrefix(unix.ByteSliceToString(name.Machine[:]), "x86_64") {
		t.Skip("32-bit test binary on a 64-bit kernel: the host's programs are another architecture")
	}
}

// With the filter on, this process and what it starts can no longer take user or group 0,
// not even as root with every capability, while starting a command as a daemon's user (RunAs)
// still works and the command inherits the filter. The filter cannot be taken off again, so
// the test runs in a child of the test binary.
func TestDenyRootRefusesRootAndStillStartsADaemonUser(t *testing.T) {
	t.Parallel()

	skipOn64BitKernel(t)

	if os.Getenv("CHILDPROC_DENY_ROOT") == "1" {
		denyRootChild(t)

		return
	}

	cmd := exec.CommandContext(t.Context(), os.Args[0],
		"-test.v", "-test.run=^TestDenyRootRefusesRootAndStillStartsADaemonUser$")

	cmd.Env = append(os.Environ(), "CHILDPROC_DENY_ROOT=1")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if strings.Contains(string(out), "--- SKIP") {
		skipOrFail(t, strings.TrimSpace(string(out)))
	}
}

// denyRootChild is TestDenyRootRefusesRootAndStillStartsADaemonUser in the child.
func denyRootChild(t *testing.T) {
	t.Helper()

	err := DenyRoot()
	if errors.Is(err, syscall.ENOSYS) {
		skipOrFail(t, "this kernel has no seccomp filter")
	} else if err != nil {
		t.Fatal(err)
	}

	status, err := os.ReadFile("/proc/thread-self/status")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"NoNewPrivs:\t1\n", "Seccomp:\t2\n"} {
		if !strings.Contains(string(status), want) {
			t.Errorf("this thread's status lacks %q", want)
		}
	}

	if os.Geteuid() != 0 {
		err = syscall.Setuid(os.Getuid())
		if err != nil {
			t.Errorf("setuid to this process's own user: %v", err)
		}

		// The one call that tells: without the filter the kernel ignores it and reports no error.
		err = unix.Setfsuid(0)
		if !errors.Is(err, syscall.EPERM) {
			t.Errorf("setfsuid(0): %v, want EPERM", err)
		}

		skipOrFail(t, "refusing root to a process that could take it needs root")
	}

	for _, attempt := range AttemptRoot() {
		if !errors.Is(attempt.Err, syscall.EPERM) {
			t.Errorf("%s: %v, want EPERM", attempt.Call, attempt.Err)
		}
	}

	daemonUserStarts(t)
}

// daemonUserStarts starts a command as nobody the way soundtapd starts a media daemon.
func daemonUserStarts(t *testing.T) {
	t.Helper()

	uid, _, err := Lookup("nobody")
	if err != nil {
		skipOrFail(t, err)
	}

	cmd := exec.CommandContext(t.Context(), "sh", "-c", `id -u; grep -E "^(NoNewPrivs|Seccomp):" /proc/self/status`)

	err = RunAs(cmd, "nobody")
	if err != nil {
		t.Fatal(err)
	}

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("start as nobody: %v", err)
	}

	want := strconv.FormatUint(uint64(uid), 10) + "\nNoNewPrivs:\t1\nSeccomp:\t2\n"
	if string(out) != want {
		t.Errorf("as nobody: %q, want %q", out, want)
	}
}

// ExecAs hands over a program that is filtered from its first step: as nobody, holding the
// two capabilities ExecAs was asked for, with no_new_privs and the filter. ExecAs replaces
// the process, so the test runs it in a child of the test binary.
func TestExecAsStartsTheProgramFiltered(t *testing.T) {
	t.Parallel()

	skipOn64BitKernel(t)

	const status = `grep -E "^(Uid|Gid|Groups|CapEff|NoNewPrivs|Seccomp):" /proc/self/status`

	if os.Getenv("CHILDPROC_EXEC_AS") == "1" {
		err := ExecAs("nobody", nil, []uintptr{CapSetgid, CapSetuid}, "/bin/sh", []string{"sh", "-c", status}, nil)
		if errors.Is(err, errNotRoot) || errors.Is(err, syscall.ENOTSUP) {
			skipOrFail(t, "needs root and a pure Go build: ", err)
		}

		t.Fatal(err)
	}

	uid, gid, err := Lookup("nobody")
	if err != nil {
		skipOrFail(t, err)
	}

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.v", "-test.run=^TestExecAsStartsTheProgramFiltered$")

	cmd.Env = append(os.Environ(), "CHILDPROC_EXEC_AS=1")

	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "--- SKIP") {
		skipOrFail(t, strings.TrimSpace(string(out)))
	}

	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	id := strconv.FormatUint(uint64(uid), 10)
	group := strconv.FormatUint(uint64(gid), 10)

	for _, want := range []string{
		"Uid:\t" + id + "\t" + id + "\t" + id + "\t" + id + "\n",
		"Gid:\t" + group + "\t" + group + "\t" + group + "\t" + group + "\n", "Groups:\t" + group + " \n",
		"CapEff:\t00000000000000c0\n", "NoNewPrivs:\t1\n", "Seccomp:\t2\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the program's status lacks %q:\n%s", want, out)
		}
	}
}
