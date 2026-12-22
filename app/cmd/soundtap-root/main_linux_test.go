// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/rootd"
)

// Only the child sees the fake account, partition table and /run socket.
func TestServe(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("serve requires root inside the test container")
	}

	if os.Getenv("SOUNDTAP_TEST_ROOT") == "1" {
		err := syscall.Chroot(".")
		if err != nil {
			t.Fatal(err)
		}

		if code := serve(); code != 0 {
			t.Fatalf("serve exited with %d", code)
		}

		return
	}

	t.Parallel()

	dir := t.TempDir()
	for name, data := range map[string]string{
		"etc/passwd":   "soundtapd:x:1000:1000::/:/bin/false\n",
		"proc/cmdline": "root=ubi0:rootfs ubi.mtd=8,2048\n",
		"proc/mtd":     "mtd6: 00500000 00020000 \"NAND.Kernel-Ping\"\n",
	} {
		path := filepath.Join(dir, name)

		err := os.MkdirAll(filepath.Dir(path), 0o700)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(path, []byte(data), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Under go test -cover the child, which gets neither -test.gocoverdir nor GOCOVERDIR,
	// writes its coverage data to a new directory under /tmp on exit, and exits 2 when the
	// chroot has none.
	err := os.Mkdir(filepath.Join(dir, "tmp"), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServe$")
	cmd.Dir = dir
	cmd.Env = []string{"SOUNDTAP_TEST_ROOT=1"}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}

	err = cmd.Start()
	if err != nil {
		t.Fatal(err)
	}

	// bind creates the socket path before listen can accept connections.
	// The helper logs readiness after Listen returns and signals are set up.
	logs := bufio.NewReader(io.TeeReader(stderr, os.Stderr))
	for {
		line, readErr := logs.ReadString('\n')
		if readErr != nil {
			cancel()
			t.Fatalf("waiting for helper readiness: %v (exit: %v)", readErr, cmd.Wait())
		}

		if strings.Contains(line, " msg=listening ") {
			break
		}
	}

	socket := filepath.Join(dir, rootd.DefaultSocket)

	var req rootd.Request

	req.Op, req.MTD = rootd.OpNANDErase, 6

	_, err = rootd.NewClient(socket).Do(&req)
	if err == nil || !strings.Contains(err.Error(), "(NAND.Kernel-Ping) may not be written") {
		t.Errorf("expected refusal for the running kernel, got %v", err)
	}

	err = cmd.Process.Signal(syscall.SIGTERM)
	if err != nil {
		t.Fatal(err)
	}

	_, err = io.Copy(io.Discard, logs)
	if err != nil {
		t.Error(err)
	}

	err = cmd.Wait()
	if err != nil {
		t.Fatal(err)
	}
}
