// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func TestGzipAssets(t *testing.T) {
	t.Parallel()

	script := bytes.Repeat([]byte("console.log('soundtap');\n"), 400)
	files := fstest.MapFS{
		"assets/app.js":   {Data: script},
		"assets/logo.png": {Data: []byte("png")},
		"index.html":      {Data: []byte("<html>")},
	}
	assets := newGzipAssets(files, http.FileServer(http.FS(files)))
	get := func(p, enc string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, http.NoBody)
		if enc != "" {
			r.Header.Set("Accept-Encoding", enc)
		}

		w := httptest.NewRecorder()
		assets.ServeHTTP(w, r)

		return w
	}

	rec := get("/assets/app.js", "gzip, br")
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("headers %v", rec.Header())
	}

	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := io.ReadAll(zr); !bytes.Equal(got, script) || rec.Body.Len() >= len(script) {
		t.Fatalf("round trip %d bytes, compressed %d", len(got), rec.Body.Len())
	}

	if ct := rec.Header().Get("Content-Type"); ct != "text/javascript; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	// Not accepted, refused with q=0, not text, outside /assets: the plain file.
	for _, testCase := range [][2]string{
		{"/assets/app.js", ""},
		{"/assets/app.js", "gzip;q=0"},
		{"/assets/logo.png", "gzip"},
		{"/", "gzip"},
	} {
		if w := get(testCase[0], testCase[1]); w.Header().Get("Content-Encoding") != "" || w.Code != http.StatusOK {
			t.Fatalf("%v: encoding %q code %d", testCase, w.Header().Get("Content-Encoding"), w.Code)
		}
	}
}

// warm compresses every text asset ahead, and a name that is not there leaves no entry
// behind: requests for made-up names must not grow the cache.
func TestGzipAssetsWarmAndUnknownNames(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"assets/app.js":    {Data: bytes.Repeat([]byte("let a = 1;\n"), 100)},
		"assets/app.css":   {Data: []byte("body{}")},
		"assets/logo.png":  {Data: []byte("png")},
		"assets/sub/x.svg": {Data: []byte("<svg/>")},
	}
	assets := newGzipAssets(files, http.FileServer(http.FS(files)))
	assets.warm()

	for _, name := range []string{"assets/app.js", "assets/app.css", "assets/sub/x.svg"} {
		entry, ok := assets.cache[name]
		if !ok || !entry.ok || len(entry.body) == 0 {
			t.Errorf("%s not compressed ahead", name)
		}
	}

	if _, ok := assets.cache["assets/logo.png"]; ok {
		t.Error("an image was compressed")
	}

	for i := range 50 {
		if _, ok := assets.compressed(fmt.Sprintf("assets/missing-%d.js", i)); ok {
			t.Fatal("a missing file compressed")
		}
	}

	if len(assets.cache) != 3 {
		t.Errorf("cache holds %d entries, want 3", len(assets.cache))
	}
}

// gatedFS holds the read of one file until its gate opens, and says when that read began.
type gatedFS struct {
	fstest.MapFS

	name    string
	reading chan struct{}
	gate    chan struct{}
}

func (g gatedFS) ReadFile(name string) ([]byte, error) {
	if name == g.name {
		close(g.reading)
		<-g.gate
	}

	return g.MapFS.ReadFile(name) //nolint:wrapcheck // a test stand-in
}

// One file's compression holds only the requests for that file: while a script is being
// compressed, another asset is compressed and served, and the script's request is answered
// gzipped once its own compression ends.
func TestGzipAssetsCompressionHoldsOnlyItsFile(t *testing.T) {
	t.Parallel()

	files := gatedFS{
		MapFS: fstest.MapFS{
			"assets/slow.js": {Data: bytes.Repeat([]byte("let a = 1;\n"), 100)},
			"assets/app.css": {Data: bytes.Repeat([]byte("body{}\n"), 100)},
		},
		name: "assets/slow.js", reading: make(chan struct{}), gate: make(chan struct{}),
	}
	assets := newGzipAssets(files, http.FileServer(http.FS(files)))
	get := func(p string) <-chan *httptest.ResponseRecorder {
		done := make(chan *httptest.ResponseRecorder, 1)

		go func() {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, http.NoBody)
			r.Header.Set("Accept-Encoding", "gzip")

			w := httptest.NewRecorder()
			assets.ServeHTTP(w, r)

			done <- w
		}()

		return done
	}

	// A failure before the gate opens must not strand the script's request.
	openGate := sync.OnceFunc(func() { close(files.gate) })
	t.Cleanup(openGate)

	// The waits below are deadlock guards only: each step takes milliseconds when nothing
	// holds it.
	const guard = 30 * time.Second

	slow := get("/assets/slow.js")

	select {
	case <-files.reading:
	case <-time.After(guard):
		t.Fatal("slow.js was never read")
	}

	select {
	case rec := <-get("/assets/app.css"):
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("app.css headers %v", rec.Header())
		}
	case <-time.After(guard):
		t.Fatal("app.css waited for slow.js's compression")
	}

	openGate()

	select {
	case rec := <-slow:
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("slow.js headers %v", rec.Header())
		}
	case <-time.After(guard):
		t.Fatal("slow.js was never answered")
	}
}
