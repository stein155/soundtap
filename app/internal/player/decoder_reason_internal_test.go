// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import "testing"

func TestDecoderReason(t *testing.T) {
	t.Parallel()

	for _, scenario := range []struct{ output, want string }{
		{"Temporary failure in name resolution", reasonDNS},
		{"Connection refused", reasonConnect},
		{"Connection timed out", reasonConnect},
		{"TLS handshake failed: certificate verify failed", reasonTLS},
		{"HTTP error 404 Not Found", reasonNoStream},
		{"Server returned 500 Internal Server Error", reasonNoStream},
		{"Error opening input: End of file", reasonNoAudio},
		{"unexpected decoder error", ""},
	} {
		if got := decoderReason(scenario.output); got != scenario.want {
			t.Errorf("%q: got %q, want %q", scenario.output, got, scenario.want)
		}
	}

	if got := neverPlayedReason(nil, ""); got != reasonDecoderExit {
		t.Errorf("unknown: got %q", got)
	}
}
