// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// discoveryStatus accepts only fixed codes: the files must never expose credentials or
// arbitrary strings, even if the media process or its state directory is compromised.
func (c *Client) discoveryStatus() (string, string) {
	const maxCodeBytes = 128

	read := func(name string) string {
		file, err := os.OpenFile(filepath.Join(c.DiscoveryDir, name), os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return ""
		}
		defer file.Close()

		// O_NONBLOCK and this check: a FIFO planted by the media process must not hang status.
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return ""
		}

		b, err := io.ReadAll(io.LimitReader(file, maxCodeBytes+1))
		if err != nil || len(b) > maxCodeBytes {
			return ""
		}

		return strings.TrimSpace(string(b))
	}

	state := read("discovery-state")
	switch state {
	case "starting", "registered", "failed":
	default:
		state = "unknown"
	}

	lastError := read("discovery-error")
	switch lastError {
	case "collision", "avahi_failure", "avahi_disconnected", "avahi_error", "address_family_not_supported",
		"initialization_failed", "server_error":
	default:
		lastError = ""
	}

	return state, lastError
}
