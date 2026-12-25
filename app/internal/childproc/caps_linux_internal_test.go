// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build linux

package childproc

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// A network tool still starts where its capabilities cannot be raised: as root (which has
// them) and as a user without them (a development run), NetTool leaves the command alone.
func TestNetToolNeverStopsAStart(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "true")
	NetTool(cmd)

	if os.Geteuid() == 0 && cmd.SysProcAttr != nil && len(cmd.SysProcAttr.AmbientCaps) > 0 {
		t.Error("root got ambient capabilities it already has")
	}

	err := cmd.Run()
	if err != nil {
		t.Fatal(err)
	}
}

// The capability check reads this process's own set: root holds CAP_SETUID, and RunAs
// switches users then.
func TestHasCapMatchesRoot(t *testing.T) {
	t.Parallel()

	if os.Geteuid() != 0 {
		skipOrFail(t, "needs root")
	}

	if !HasCap(CapSetuid) || !mayRunAs() {
		t.Error("root without CAP_SETUID")
	}
}

// Clearing ambient capabilities works on every thread of a pure-Go process; soundtapd
// does it first thing.
func TestClearAmbient(t *testing.T) {
	t.Parallel()

	err := ClearAmbient()
	if errors.Is(err, syscall.ENOTSUP) {
		skipOrFail(t, "a cgo build: AllThreadsSyscall is pure Go only, as soundtapd is built")
	} else if err != nil {
		t.Fatal(err)
	}
}

// ClearInheritable empties the inheritable set and keeps the effective and permitted ones;
// as root, a child moved to another user with KeepCaps still gets its capability as an
// ambient one afterwards, since Go raises it from the permitted set. The test changes
// this process's capabilities, so it runs again in a child of the test binary.
func TestClearInheritableKeepsWhatChildrenGet(t *testing.T) {
	t.Parallel()

	if os.Getenv("CHILDPROC_CLEAR_INHERITABLE") == "1" {
		clearInheritableChild(t)

		return
	}

	cmd := exec.CommandContext(t.Context(), os.Args[0],
		"-test.v", "-test.run=^TestClearInheritableKeepsWhatChildrenGet$")

	cmd.Env = append(os.Environ(), "CHILDPROC_CLEAR_INHERITABLE=1")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if strings.Contains(string(out), "--- SKIP") {
		skipOrFail(t, strings.TrimSpace(string(out)))
	}
}

// clearInheritableChild is TestClearInheritableKeepsWhatChildrenGet in the child.
func clearInheritableChild(t *testing.T) {
	t.Helper()

	before, err := capget()
	if err != nil {
		t.Fatal(err)
	}

	err = ClearInheritable()
	if errors.Is(err, syscall.ENOTSUP) {
		skipOrFail(t, "a cgo build: AllThreadsSyscall is pure Go only, as soundtapd is built")
	} else if err != nil {
		t.Fatal(err)
	}

	after, err := capget()
	if err != nil {
		t.Fatal(err)
	}

	for i := range after {
		if after[i].inheritable != 0 || after[i].permitted != before[i].permitted ||
			after[i].effective != before[i].effective {
			t.Fatalf("caps word %d: before %+v, after %+v", i, before[i], after[i])
		}
	}

	if os.Geteuid() != 0 {
		skipOrFail(t, "the child-capability half needs root")
	}

	cmd := exec.CommandContext(t.Context(), "grep", "^CapAmb:", "/proc/self/status")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534, Groups: []uint32{}}}
	KeepCaps(cmd, []uintptr{CapNetBindService})

	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(out), "0000000000000400") {
		t.Fatalf("child's ambient set %q lacks CAP_NET_BIND_SERVICE", strings.TrimSpace(string(out)))
	}
}
