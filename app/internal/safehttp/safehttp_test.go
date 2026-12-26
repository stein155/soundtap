// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package safehttp_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

func TestGetJSON(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json" {
			http.Error(w, "no", http.StatusNotFound)

			return
		}

		_, _ = w.Write([]byte(`{"tag_name":"v9"}`))
	}))
	defer server.Close()

	var rel struct {
		TagName string `json:"tag_name"`
	}

	err := safehttp.GetJSON(t.Context(), server.Client(), "test", server.URL+"/nope", &rel)
	if err == nil {
		t.Fatal("GetJSON of a 404 should fail")
	}

	err = safehttp.GetJSON(t.Context(), server.Client(), "test", server.URL+"/json", &rel)
	if err != nil {
		t.Fatalf("GetJSON: %v", err)
	}

	if rel.TagName != "v9" {
		t.Fatalf("GetJSON tag = %q, want v9", rel.TagName)
	}
}

func TestPublicIP(t *testing.T) {
	t.Parallel()

	for addr, want := range map[string]bool{
		"1.1.1.1": true, "8.8.8.8": true, "2606:4700:4700::1111": true, "192.0.0.9": true,
		"2001:4:112::1": true, "100.63.255.255": true, "100.128.0.0": true,
		"100.64.0.1": false, "100.100.100.200": false, "100.127.255.254": false,
		"203.0.113.1": false, "203.0.113.2": false, "::ffff:203.0.113.2": false,
		"192.0.2.1": false, "198.51.100.7": false, "198.18.0.1": false, "240.0.0.1": false,
		"255.255.255.255": false, "0.1.2.3": false, "10.0.0.1": false, "127.0.0.1": false,
		"169.254.1.1": false, "::1": false, "fd00::1": false, "fe80::1": false,
		"2001:db8::1": false, "3fff::1": false, "64:ff9b:1::1": false, "100::1": false,
		// NAT64 reaches the IPv4 address it embeds: 8.8.8.8, 10.0.0.1, 127.0.0.1.
		"64:ff9b::808:808": true, "64:ff9b::a00:1": false, "64:ff9b::7f00:1": false,
	} {
		if got := safehttp.PublicIP(net.ParseIP(addr)); got != want {
			t.Errorf("PublicIP(%s) = %v, want %v", addr, got, want)
		}
	}
}

// A URL in a log line keeps its host, path and query and loses who it logs in as.
func TestLogURLDropsUserinfo(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"http://user:secret@radio.example/live.mp3":        "http://radio.example/live.mp3",
		"https://token@cdn.example:8443/a?b=c":             "https://cdn.example:8443/a?b=c",
		"http://u:p@ss@radio.example/x":                    "http://radio.example/x",
		"play http://a:b@one.example/ then http://two.ex/": "play http://one.example/ then http://two.ex/",
		"http://radio.example/live?mail=me@example.org":    "http://radio.example/live?mail=me@example.org",
		"s24896": "s24896",
	} {
		if got := safehttp.LogURL(text); got != want {
			t.Errorf("LogURL(%q) = %q, want %q", text, got, want)
		}
	}

	err := safehttp.HTTPStatusError{URL: "http://user:secret@radio.example/x", Status: http.StatusNotFound}
	if got := err.Error(); got != "http://radio.example/x status 404" {
		t.Errorf("HTTPStatusError = %q", got)
	}
}

// A query parameter that names a credential loses its value; the others stay, so the
// log still says which stream it was.
func TestLogURLDropsQueryCredentials(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"https://s.example/live?key=abc123":                  "https://s.example/live?key=<redacted>",
		"https://s.example/live?b=1&token=abc123&c=2":        "https://s.example/live?b=1&token=<redacted>&c=2",
		"https://s.example/live?access_token=abc123#x":       "https://s.example/live?access_token=<redacted>#x",
		"https://s.example/live?API_KEY=abc123":              "https://s.example/live?API_KEY=<redacted>",
		"play https://s.example/a?pwd=abc123 then stop":      "play https://s.example/a?pwd=<redacted> then stop",
		"http://u:p@s.example/a?sig=abc123":                  "http://s.example/a?sig=<redacted>",
		"https://s.example/live?monkey=1&keyword=2&type=aac": "https://s.example/live?monkey=1&keyword=2&type=aac",
	} {
		if got := safehttp.LogURL(text); got != want {
			t.Errorf("LogURL(%q) = %q, want %q", text, got, want)
		}
	}
}

// A premium stream may take its listen key as the whole query, without a name: it goes too.
// A query that reads as a name or a number (a cache-buster) stays.
func TestLogURLDropsABareQueryKey(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"http://prem.example:80/trance_hi?a1b2c3d4e5f6a7b8c9d0e1f2": "http://prem.example:80/trance_hi?<redacted>",
		`open "http://p.example/x?a1b2c3d4e5f6a7b8": 403`:           `open "http://p.example/x?<redacted>": 403`,
		"http://p.example/x?a1b2c3d4e5f6a7b8&type=aac":              "http://p.example/x?<redacted>&type=aac",
		"http://p.example/x?1703601234567":                          "http://p.example/x?1703601234567",
		"http://p.example/x?listen":                                 "http://p.example/x?listen",
		"http://p.example/x?a1b2c3d4e5f6a7b8=1":                     "http://p.example/x?a1b2c3d4e5f6a7b8=1",
		"http://p.example/x?QWxhZGRpbjpvcGVuIHNlc2FtZQ==":           "http://p.example/x?<redacted>",
		"http://p.example/x?A1B2C3-D4E5F6-A7B8C9":                   "http://p.example/x?<redacted>",
		"http://p.example/x?type=aac&a1b2c3d4e5f6a7b8":              "http://p.example/x?type=aac&<redacted>",
		"http://p.example/x?a1b2c3d4e5f6a7b8&token=abc":             "http://p.example/x?<redacted>&token=<redacted>",
		"(see http://p.example/x?a1b2c3d4e5f6a7b8)":                 "(see http://p.example/x?<redacted>)",
		"http://p.example/p?http://h.ex/x123abc456def":              "http://p.example/p?http://h.ex/x123abc456def",
		"http://p.example/x?/live/stream128kbps":                    "http://p.example/x?/live/stream128kbps",
	} {
		if got := safehttp.LogURL(text); got != want {
			t.Errorf("LogURL(%q) = %q, want %q", text, got, want)
		}
	}
}

// Some hosts put a private feed's token in the path instead: a part that reads as a key (a
// UUID, or a long run of letters and digits) goes, the names around it stay.
func TestLogPrivateURLDropsATokenInThePath(t *testing.T) {
	t.Parallel()

	for _, pair := range [][2]string{
		{
			"https://api.example/feed/podcast/123456/private/1b2c3d4e-5f60-4a1b-8c2d-3e4f5a6b7c8d.rss",
			"https://api.example/feed/podcast/123456/private/<redacted>.rss",
		},
		{`Get "https://show.example/feeds/x7Kp2mQ9vR4tL8wN": EOF`, `Get "https://show.example/feeds/<redacted>": EOF`},
		{"https://show.example/feeds/Xk3_pQ9-aB7cD2eF4gH6.rss", "https://show.example/feeds/<redacted>.rss"},
		{"https://cdn.example/e/x7Kp2mQ9vR4tL8wN/42.mp3?s=1", "https://cdn.example/e/<redacted>/42.mp3?<redacted>"},
		{
			"https://f.example/episodes/the-big-interview-20241226.mp3",
			"https://f.example/episodes/the-big-interview-20241226.mp3",
		},
		{
			"https://f.example/feed/podcast/1234567890123/rss.xml",
			"https://f.example/feed/podcast/1234567890123/rss.xml",
		},
	} {
		if got := safehttp.LogPrivateURL(pair[0]); got != pair[1] {
			t.Errorf("LogPrivateURL(%q) = %q, want %q", pair[0], got, pair[1])
		}
	}
}

// A private feed or one of its episodes may carry its subscriber's token in a parameter of any
// name, so its whole query goes; the path stays, to tell which feed it was.
func TestLogPrivateURLDropsTheQuery(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"https://f.example/a.xml?private=abc&x=1":   "https://f.example/a.xml?<redacted>",
		"https://u:p@f.example/a.xml":               "https://f.example/a.xml",
		`Get "https://f.example/e.mp3?s=abc": away`: `Get "https://f.example/e.mp3?<redacted>": away`,
		`Get \"https://f.example/e.mp3?s=abc#t\"`:   `Get \"https://f.example/e.mp3?<redacted>#t\"`,
		"https://f.example/a.xml":                   "https://f.example/a.xml",
	} {
		if got := safehttp.LogPrivateURL(text); got != want {
			t.Errorf("LogPrivateURL(%q) = %q, want %q", text, got, want)
		}
	}
}
