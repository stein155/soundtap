// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Clocks running pass; an idle module or clocks in reset are named.
func TestMcASPClocksStopped(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		gblctlx uint32
		idle    bool
		want    string
	}{
		{0x1f00, false, ""},           // playing
		{0x1300, false, ""},           // stopped, clocks kept (patch 0012)
		{0, false, "clocks in reset"}, // stopped without it
		{0x1300, true, "module idle"},
	} {
		if got := mcaspClocksStopped(row.gblctlx, row.idle); got != row.want {
			t.Errorf("%#x idle %v: %q, want %q", row.gblctlx, row.idle, got, row.want)
		}
	}
}

// An underrun aplay reports wakes the check, which logs the stopped clocks once.
func TestWatchMcASPClocksAfterUnderrun(t *testing.T) {
	t.Parallel()

	var (
		count atomic.Uint64
		out   bytes.Buffer
		reads atomic.Int32
	)

	xruns := make(chan struct{}, 1)
	stderr := xrunSignal{w: countWriter{io.Discard, &count}, count: &count, ch: xruns}
	log := slog.New(slog.NewTextHandler(&out, nil))

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		read := func() (uint32, bool, error) {
			reads.Add(1)

			return 0, false, nil
		}
		watchMcASPClocks(ctx, read, xruns, log)
	}()

	for range 2 {
		_, _ = stderr.Write([]byte("underrun!!! (at least 40.1 ms long)\n"))

		for deadline := time.Now().Add(2 * time.Second); len(xruns) > 0 && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	}

	_, _ = stderr.Write([]byte("no xrun here\n"))

	cancel()
	<-done

	text := out.String()
	if strings.Count(text, "McASP transmit clocks stopped") != 1 || !strings.Contains(text, "clocks in reset") {
		t.Errorf("log:\n%s", text)
	}

	if reads.Load() < 1 {
		t.Error("no read after the underrun")
	}
}

// countWriter counts each line as an underrun, as counters.Matches does for aplay's.
type countWriter struct {
	w io.Writer
	c *atomic.Uint64
}

func (c countWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("underrun!!!")) {
		c.c.Add(1)
	}

	return c.w.Write(p) //nolint:wrapcheck // test double
}
