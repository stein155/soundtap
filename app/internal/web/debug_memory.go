// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// memoryKeys are the /proc/meminfo lines the support bundle shows: what is free, the page
// cache and tmpfs, anonymous memory, and the kernel's own.
var memoryKeys = []string{ //nolint:gochecknoglobals // a fixed list, read only
	"MemFree", "MemAvailable", "Cached", "Shmem", "AnonPages", "Slab", "SUnreclaim", "KernelStack", "PageTables",
}

// processListMin is the resident size a process must exceed to be listed.
const processListMin = 1 << 20

// memoryUse is the "memory use" section of the support bundle: the meminfo lines above,
// every process over processListMin by name with its resident, anonymous and peak sizes,
// and soundtapd's own Go heap. A production speaker has no shell to find out what took the
// memory. Only names and sizes: no command line, no path. It is read before the rest of the
// bundle is made, so the bundle does not measure itself.
func memoryUse(proc string) string {
	// The Go numbers first, before this section's own reads add to the heap.
	var stats runtime.MemStats

	runtime.ReadMemStats(&stats)

	goroutines := runtime.NumGoroutine()

	var out strings.Builder

	out.WriteString("\n== memory use ==\n")

	_, info := statusFields(filepath.Join(proc, "meminfo"))
	parts := make([]string, 0, len(memoryKeys))

	for _, key := range memoryKeys {
		if size, ok := info[key]; ok {
			parts = append(parts, key+" "+humanBytes(size))
		}
	}

	fmt.Fprintf(&out, "meminfo    : %s\n", strings.Join(parts, ", "))

	for _, p := range bigProcesses(proc) {
		fmt.Fprintf(&out, "process    : %s rss %s, anon %s, peak %s\n",
			p.name, humanBytes(p.rss), humanBytes(p.anon), humanBytes(p.peak))
	}

	fmt.Fprintf(&out, "go heap    : in use %s, idle %s, released %s, stacks %s, goroutines %d\n",
		humanBytes(stats.HeapInuse), humanBytes(stats.HeapIdle), humanBytes(stats.HeapReleased),
		humanBytes(stats.StackInuse), goroutines)

	return out.String()
}

// processMemory is one process's name and sizes from its status file.
type processMemory struct {
	name            string
	rss, anon, peak uint64
}

// bigProcesses lists the processes over processListMin, largest first. One that is gone or
// cannot be read is left out.
func bigProcesses(proc string) []processMemory {
	entries, _ := os.ReadDir(proc)

	var list []processMemory

	for _, entry := range entries {
		_, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}

		name, fields := statusFields(filepath.Join(proc, entry.Name(), "status"))
		if fields["VmRSS"] <= processListMin {
			continue // also a kernel thread, which has no VmRSS, and a process that is gone
		}

		list = append(list, processMemory{
			name: name, rss: fields["VmRSS"], anon: fields["RssAnon"], peak: fields["VmHWM"],
		})
	}

	slices.SortFunc(list, func(a, b processMemory) int { return cmp.Compare(b.rss, a.rss) })

	return list
}

// statusFields reads a /proc status or meminfo file: its Name line, the kernel's short
// name of the program and never its path or arguments, and its "Key: N kB" lines in bytes.
// A file that does not read gives none.
func statusFields(path string) (string, map[string]uint64) {
	fields := map[string]uint64{}

	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fields
	}

	name := ""

	for line := range strings.SplitSeq(string(raw), "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}

		if key == "Name" {
			name = strings.TrimSpace(rest)

			continue
		}

		rest, kib := strings.CutSuffix(strings.TrimSpace(rest), " kB")
		if !kib {
			continue
		}

		n, err := strconv.ParseUint(rest, 10, 64)
		if err == nil {
			fields[key] = n * bytesPerKiB
		}
	}

	return name, fields
}
