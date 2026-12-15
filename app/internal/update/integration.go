// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build integration

package update

import "net/http"

// SetTestSource connects the firmware integration test to its in-memory releases.
func (m *Manager) SetTestSource(transport http.RoundTripper, keys []string, synced bool) {
	m.client.Transport = transport
	m.coreDownload.Transport = transport
	m.keys = keys
	m.clockSynced = func() bool { return synced }
}
