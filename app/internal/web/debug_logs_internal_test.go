// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// The logs live in /tmp, where any process can put a FIFO under a log's name before the
// log exists. Reading the bundle must not hang on it: a plain open blocks until a writer
// comes, which on GET /api/debug or a crash report is never.
func TestLogReadersSkipAFIFO(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "soundtap-start.log")

	err := syscall.Mkfifo(path, 0o600)
	if err != nil {
		t.Skip("no FIFO here:", err)
	}

	done := make(chan string, 1)

	go func() {
		_, ok := readCapped(path, supportFileMax)
		if ok {
			done <- "readCapped read it"

			return
		}

		done <- tailFile(path, debugLogTail)
	}()

	select {
	case got := <-done:
		if got != unreadable {
			t.Errorf("FIFO log = %q, want %q", got, unreadable)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO log blocked")
	}
}

// A link planted under a log's name must not carry the file it points to into the bundle.
func TestLogReadersSkipALink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	path := filepath.Join(dir, "soundtap-install.log")

	err := os.WriteFile(secret, []byte("not for the bundle\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink(secret, path)
	if err != nil {
		t.Skip("no symbolic link here:", err)
	}

	if _, ok := readCapped(path, supportFileMax); ok {
		t.Error("readCapped followed the link")
	}

	if got := tailFile(path, debugLogTail); got != unreadable {
		t.Errorf("linked log = %q, want %q", got, unreadable)
	}
}

// wpa_supplicant's configuration is in /tmp too, and the redactor reads it before any log.
func TestRedactorSkipsAFIFOConfiguration(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "wpa_supplicant.conf")

	err := syscall.Mkfifo(path, 0o600)
	if err != nil {
		t.Skip("no FIFO here:", err)
	}

	done := make(chan struct{})

	go func() {
		defer close(done)

		new(secretCollector).wpaConf(path)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO configuration blocked")
	}
}
