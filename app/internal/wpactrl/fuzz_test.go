// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wpactrl_test

import (
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/wpactrl"
)

// FuzzParseScanResults is wpa_supplicant's SCAN_RESULTS: the names in it are whatever the
// access points in range call themselves. Every network read comes from a line of the answer.
// `go test` runs the seeds; `go test -fuzz=FuzzParseScanResults ./internal/wpactrl` searches further.
func FuzzParseScanResults(f *testing.F) {
	const head = "bssid / frequency / signal level / flags / ssid\n"

	for _, seed := range []string{
		head + "00:11:22:33:44:55\t2412\t-55\t[WPA2-PSK-CCMP][ESS]\tHome net\n",
		head + "00:11:22:33:44:55\t5180\t-70\t[ESS]\tStein\\xe2\\x80\\x99s iPhone\r\n",
		head + "aa\tx\t-1\t\t\\\"quoted\\\\\\t\\e\\n\\r\\x\\xg0\\x4\n",
		head + "aa\t1\tnot a number\t\tx\n\t\t\t\t\n",
		head + "aa\t1\t2\t3\ttab\tin\tname\\",
		"",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, out string) {
		found := wpactrl.ParseScanResults(out)
		if len(found) > strings.Count(out, "\n") {
			t.Fatalf("%d networks from %d lines", len(found), strings.Count(out, "\n")+1)
		}

		for _, bss := range found {
			if len(bss.SSID) > len(out) || !strings.Contains(out, bss.BSSID) || !strings.Contains(out, bss.Flags) {
				t.Fatalf("network %+v is not in %q", bss, out)
			}
		}
	})
}

// FuzzDecodeSSID is a network's name as wpa_supplicant prints it: undoing its escapes never
// makes the name longer, and a name without a backslash is left as it is.
func FuzzDecodeSSID(f *testing.F) {
	for _, seed := range []string{
		`Home net`, `Stein\xe2\x80\x99s iPhone`, `\"a\\b\"`, `\e\n\r\t`, `\x`, `\x4`, `\xzz`, `\`, `a\`, `\q\x00\xFF`,
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, text string) {
		name := wpactrl.DecodeSSID(text)
		if len(name) > len(text) || !strings.Contains(text, `\`) && name != text {
			t.Fatalf("%q decoded to %q", text, name)
		}
	})
}

// FuzzParseEvent is a datagram from wpa_supplicant's control socket, and the key=value
// lines of its STATUS: an event keeps its text, and every pair comes from a line.
func FuzzParseEvent(f *testing.F) {
	for _, seed := range []string{
		"<3>CTRL-EVENT-CONNECTED - Connection to 00:11:22:33:44:55 completed [id=0 id_str=]",
		"<3>CTRL-EVENT-SSID-TEMP-DISABLED id=0 ssid=\"Home\" auth_failures=1 duration=10 reason=WRONG_KEY\n",
		"<-9223372036854775809>x", "<>", "<3", "3>x", "wpa_state=COMPLETED\n ssid=Home net\r\n=x\nkey=a=b\n",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, msg string) {
		event, ok := wpactrl.ParseEvent(msg)

		whole := strings.HasSuffix(strings.TrimRight(msg, "\n"), event.Text)
		if ok && (!whole || !strings.HasPrefix(event.Text, event.Name)) {
			t.Fatalf("%q read as %+v", msg, event)
		}

		for key, value := range wpactrl.ParseKV(msg) {
			if key == "" || !strings.Contains(msg, key+"="+value) {
				t.Fatalf("pair %q=%q is not in %q", key, value, msg)
			}
		}
	})
}
