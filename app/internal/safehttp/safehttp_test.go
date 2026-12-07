// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package safehttp_test

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

func TestDownloadAndGetJSON(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bin":
			_, _ = w.Write([]byte("BINARY"))
		case "/json":
			_, _ = w.Write([]byte(`{"tag_name":"v9"}`))
		default:
			http.Error(w, "no", http.StatusNotFound)
		}
	}))
	defer server.Close()

	dst := filepath.Join(t.TempDir(), "out")

	err := safehttp.Download(t.Context(), server.Client(), "test", server.URL+"/bin", dst, 0o755)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}

	if b, _ := os.ReadFile(dst); string(b) != "BINARY" {
		t.Fatalf("downloaded %q, want BINARY", b)
	}

	err = safehttp.Download(t.Context(), server.Client(), "test", server.URL+"/nope", dst, 0o755)
	if err == nil {
		t.Fatal("Download of a 404 should fail")
	}

	var rel struct {
		TagName string `json:"tag_name"`
	}

	err = safehttp.GetJSON(t.Context(), server.Client(), "test", server.URL+"/json", &rel)
	if err != nil {
		t.Fatalf("GetJSON: %v", err)
	}

	if rel.TagName != "v9" {
		t.Fatalf("GetJSON tag = %q, want v9", rel.TagName)
	}
}

// DownloadWatched reports what is in the file so far against the announced size: once
// before the first byte, then after every write, ending at the whole.
func TestDownloadWatchedReportsBytes(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "6")
		_, _ = w.Write([]byte("BINARY"))
	}))
	defer server.Close()

	var seen [][2]int64

	dst := filepath.Join(t.TempDir(), "out")

	err := safehttp.DownloadWatched(t.Context(), server.Client(), "test", server.URL, dst, 0o644, 6,
		func(done, total int64) { seen = append(seen, [2]int64{done, total}) })
	if err != nil {
		t.Fatal(err)
	}

	if len(seen) < 2 || seen[0] != [2]int64{0, 6} || seen[len(seen)-1] != [2]int64{6, 6} {
		t.Fatalf("seen %v, want from 0 of 6 to 6 of 6", seen)
	}
}

// A body without a Content-Length that runs past the limit is cut off: dst never holds
// more than the limit and the one byte that showed it, and is removed.
func TestDownloadWatchedStopsAtTheLimit(t *testing.T) {
	t.Parallel()

	const limit = 100 << 10

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = http.NewResponseController(w).Flush() // headers out first: no Content-Length
		_, _ = w.Write(make([]byte, 4<<20))
	}))
	defer server.Close()

	var largest, total int64

	dst := filepath.Join(t.TempDir(), "out")

	err := safehttp.DownloadWatched(t.Context(), server.Client(), "test", server.URL, dst, 0o644, limit,
		func(_, announced int64) {
			total = announced

			info, statErr := os.Stat(dst)
			if statErr == nil {
				largest = max(largest, info.Size())
			}
		})
	if !errors.Is(err, safehttp.ErrTooLarge) || total != -1 {
		t.Fatalf("a body past the limit: %v with %d announced, want ErrTooLarge and no length", err, total)
	}

	if largest != limit+1 {
		t.Errorf("dst grew to %d bytes, want it to stop at %d", largest, limit+1)
	}

	_, err = os.Stat(dst)
	if !os.IsNotExist(err) {
		t.Errorf("the cut-off download was left behind: %v", err)
	}
}

// A server that announces more than the limit is refused before dst is touched, however
// little it then sends.
func TestDownloadWatchedRefusesAnAnnouncedSizePastTheLimit(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "7")
		_, _ = w.Write([]byte("BIN"))
	}))
	defer server.Close()

	dst := filepath.Join(t.TempDir(), "out")

	err := os.WriteFile(dst, []byte("old"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = safehttp.DownloadWatched(t.Context(), server.Client(), "test", server.URL, dst, 0o644, 6,
		func(done, total int64) { t.Errorf("seen(%d, %d) for a refused download", done, total) })
	if !errors.Is(err, safehttp.ErrTooLarge) {
		t.Fatalf("7 bytes announced against a limit of 6: %v, want ErrTooLarge", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "old" {
		t.Errorf("dst after the refusal: %q, %v; want it untouched", got, err)
	}
}

func TestDownloadRemovesPartialFile(t *testing.T) {
	t.Parallel()

	// An upstream that dies mid-body (Content-Length says 10, sends 5) must not
	// leave a truncated file behind.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte("short"))
	}))
	defer server.Close()

	dst := filepath.Join(t.TempDir(), "out")

	err := safehttp.Download(t.Context(), server.Client(), "test", server.URL, dst, 0o755)
	if err == nil {
		t.Fatal("Download succeeded, want error")
	}

	_, err = os.Stat(dst)
	if !os.IsNotExist(err) {
		t.Fatalf("partial file exists after failed download: %v", err)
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
