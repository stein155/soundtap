// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The memory section names the meminfo lines and every process over 1 MiB, largest first,
// by name and sizes only; a process of 1 MiB or less, a kernel thread and a process that
// is gone are left out without an error.
func TestMemoryUseListsWhatUsesTheMemory(t *testing.T) {
	t.Parallel()

	proc := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(proc, name)

		err := os.MkdirAll(filepath.Dir(path), 0o700)
		if err == nil {
			err = os.WriteFile(path, []byte(text), 0o600)
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	write("meminfo", "MemTotal: 118000 kB\nMemFree: 2048 kB\nMemAvailable: 40960 kB\nCached: 30720 kB\n"+
		"Shmem: 4096 kB\nAnonPages: 51200 kB\nSlab: 8192 kB\nSUnreclaim: 3072 kB\nKernelStack: 1024 kB\n"+
		"PageTables: 512 kB\n")
	// The larger process has the later pid: the listing is sorted by size, not by /proc.
	write("100/status", "Name:\tlibrespot\nVmHWM:\t   12288 kB\nVmRSS:\t   10240 kB\nRssAnon:\t    8192 kB\n")
	write("200/status", "Name:\tsoundtapd\nVmHWM:\t   40960 kB\nVmRSS:\t   30720 kB\nRssAnon:\t   20480 kB\n")
	write("200/cmdline", "/opt/soundtap/soundtapd\x00-secret\x00")
	write("300/status", "Name:\tudhcpc\nVmHWM:\t 1024 kB\nVmRSS:\t 1024 kB\nRssAnon:\t 100 kB\n")
	write("2/status", "Name:\tkthreadd\nThreads:\t1\n")
	write("400/comm", "gone\n") // a process that ended between the listing and the read

	got := memoryUse(proc)

	for _, want := range []string{
		"meminfo    : MemFree 2.0 MiB, MemAvailable 40.0 MiB, Cached 30.0 MiB, Shmem 4.0 MiB, " +
			"AnonPages 50.0 MiB, Slab 8.0 MiB, SUnreclaim 3.0 MiB, KernelStack 1.0 MiB, PageTables 512.0 KiB\n",
		"process    : soundtapd rss 30.0 MiB, anon 20.0 MiB, peak 40.0 MiB\n" +
			"process    : librespot rss 10.0 MiB, anon 8.0 MiB, peak 12.0 MiB\n",
		"go heap    : in use ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("memory section lacks %q:\n%s", want, got)
		}
	}

	for _, left := range []string{"udhcpc", "kthreadd", "gone", "secret", "/opt"} {
		if strings.Contains(got, left) {
			t.Errorf("memory section names %q:\n%s", left, got)
		}
	}
}
