// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package testexec_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/testexec"
)

// A FIFO holds the write open until a reader arrives. Fork must wait throughout
// that interval, even when another goroutine is about to start a process.
//
//nolint:paralleltest // it observes the process-wide fork lock.
func TestWriteFileBlocksForkUntilWriteCloses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fifo")

	err := syscall.Mkfifo(path, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- testexec.WriteFile(path, []byte("x"), 0o755) }()

	locked := false
	deadline := time.After(time.Second)

loop:
	for {
		if !syscall.ForkLock.TryLock() {
			locked = true

			break
		}

		syscall.ForkLock.Unlock()

		select {
		case <-deadline:
			break loop
		default:
			time.Sleep(time.Millisecond)
		}
	}

	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	var b [1]byte

	_, err = reader.Read(b[:])
	_ = reader.Close()

	if err != nil {
		t.Fatal(err)
	}

	err = <-done
	if err != nil {
		t.Fatal(err)
	}

	if !locked {
		t.Fatal("fork was not blocked while the executable was open for writing")
	}
}
