// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A reboot logs the kernel's reboot mode as it stands just before it; a missing or empty
// file logs unknown.
func TestLogRebootMode(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	for _, step := range []struct {
		file *string
		want string
	}{
		{new("cold\n"), "rebootMode=cold"},
		{new("warm\n"), "rebootMode=warm"},
		{new(""), "rebootMode=unknown"},
		{nil, "rebootMode=unknown"},
	} {
		path := filepath.Join(dir, "mode")
		_ = os.Remove(path)

		if step.file != nil {
			err := os.WriteFile(path, []byte(*step.file), 0o600)
			if err != nil {
				t.Fatal(err)
			}
		}

		var out bytes.Buffer

		logRebootMode(slog.New(slog.NewTextHandler(&out, nil)), path)

		if line := out.String(); !strings.Contains(line, `msg=rebooting `+step.want+"\n") {
			t.Errorf("logged %q, want %s", line, step.want)
		}
	}
}
