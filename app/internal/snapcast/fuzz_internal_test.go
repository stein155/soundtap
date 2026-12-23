// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package snapcast

import (
	"strings"
	"testing"
)

// FuzzReadResponse feeds readResponse what snapserver may write on its control connection,
// notifications included: it must never panic. `go test` runs the seeds;
// `go test -fuzz=FuzzReadResponse ./internal/snapcast` searches further.
func FuzzReadResponse(f *testing.F) {
	for _, seed := range []string{
		`{"jsonrpc":"2.0","id":1,"result":{"server":{"groups":[{"id":"g","clients":[{"id":"c"}]}]}}}` + "\n",
		`{"jsonrpc":"2.0","method":"Client.OnVolumeChanged","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n",
		`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"Method not found"}}` + "\n",
		`{"jsonrpc":"2.0","id":2,"result":{}}` + "\n",
		`{"jsonrpc":"1.0","id":1,"result":{}}` + "\n",
		`{"jsonrpc":"2.0","id":1,"result":null}`,
		strings.Repeat(`{"jsonrpc":"2.0","method":"x"}`+"\n", maxNotifications+2),
	} {
		f.Add(seed)
	}

	f.Fuzz(func(_ *testing.T, stream string) {
		var status Status

		_ = readResponse(strings.NewReader(stream), &status)
	})
}
