// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

package web_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/soloist"
	"github.com/stein155/soundtap/app/internal/web"
)

// fakeSetup is soloist.Setup without Spotify: it keeps the key it was given.
type fakeSetup struct {
	mu  sync.Mutex
	key string
}

func (f *fakeSetup) Status() soloist.Status {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.key == "" {
		return soloist.Status{State: soloist.StateNoKey, Done: 0, Total: 0, Reason: "", Build: ""}
	}

	return soloist.Status{State: soloist.StateDownloading, Done: 10, Total: 100, Reason: "", Build: ""}
}

func (f *fakeSetup) SetKey(_ context.Context, key string) error {
	if strings.Contains(key, " ") {
		return soloist.ErrKey
	}

	f.mu.Lock()
	f.key = key
	f.mu.Unlock()

	return nil
}

func (f *fakeSetup) Remove(context.Context) error {
	f.mu.Lock()
	f.key = ""
	f.mu.Unlock()

	return nil
}

func TestSpotifySetupTakesTheKeyAndNeverGivesItBack(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()

	rec := do(t, handler, http.MethodGet, "/api/spotify/setup", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("without a setup: %d", rec.Code)
	}

	setup := &fakeSetup{mu: sync.Mutex{}, key: ""}

	srv.AttachForTest(func(a *web.Attached) { a.Spotify.Setup = setup })

	checkResponse(t, loadSpec(t), "/api/spotify/setup", do(t, handler, http.MethodGet, "/api/spotify/setup", ""))

	rec = do(t, handler, http.MethodPost, "/api/spotify/setup", `{"key":"two words"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
		t.Fatalf("a key Soloist would not take: %d %s", rec.Code, rec.Body)
	}

	const key = "k3y-f0r-s0l01st"

	rec = do(t, handler, http.MethodPost, "/api/spotify/setup", `{"key":"`+key+`"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"downloading"`) {
		t.Fatalf("set key: %d %s", rec.Code, rec.Body)
	}

	if setup.key != key || strings.Contains(rec.Body.String(), key) {
		t.Fatalf("stored %q, answered %s", setup.key, rec.Body)
	}

	rec = do(t, handler, http.MethodGet, "/api/spotify/setup", "")
	if strings.Contains(rec.Body.String(), key) || !strings.Contains(rec.Body.String(), `"done":10`) {
		t.Fatalf("status: %s", rec.Body)
	}

	rec = do(t, handler, http.MethodDelete, "/api/spotify/setup", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"noKey"`) || setup.key != "" {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
}

// fakeSoloistArchive is Spotify's download with a shell script for the player, which is
// never in the repository: it names a build and keeps what setup-api-key reads.
func fakeSoloistArchive(t *testing.T) []byte {
	t.Helper()

	const script = "#!/bin/sh\ncase \"$1\" in\n" +
		"--version) echo 'soloist 2.1.1.31 build 100 (20270101) fake' ;;\n" +
		"setup-api-key) mkdir -p \"$3\" && cat > \"$3/key\" ;;\n*) exit 1 ;;\nesac\n"

	var buf bytes.Buffer

	zipped := gzip.NewWriter(&buf)
	archive := tar.NewWriter(zipped)

	header := &tar.Header{Name: "soloist", Mode: 0o755, Size: int64(len(script)), Typeflag: tar.TypeReg}

	err := archive.WriteHeader(header)
	if err == nil {
		_, err = archive.Write([]byte(script))
	}

	if err != nil || archive.Close() != nil || zipped.Close() != nil {
		t.Fatal("fake archive", err)
	}

	return buf.Bytes()
}

// From the app's POST to a player that holds the key: the download from "Spotify" over
// TLS, the check, the unpack and setup-api-key, all of soloist.Setup against a fake.
func TestSpotifySetupEndToEnd(t *testing.T) {
	t.Parallel()

	body := fakeSoloistArchive(t)
	// Like Spotify's CDN it names the build (ETag), so a second look (Run's first round can
	// meet the key the POST just stored, and the POST kicks too) fetches nothing.
	cdn := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"b100"`)

		if r.Header.Get("If-None-Match") == `"b100"` {
			w.WriteHeader(http.StatusNotModified)

			return
		}

		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	}))
	t.Cleanup(cdn.Close)

	var restarts atomic.Int32

	root := t.TempDir()
	hooks := soloist.Hooks{
		Restart: func() { restarts.Add(1) }, Stop: func() {}, Playing: func() bool { return false },
		Connected: nil, KeyRefused: nil,
	}
	setup := soloist.New(hooks, cdn.Client(), nil, slog.New(slog.DiscardHandler))
	setup.URL = cdn.URL
	setup.Dir = filepath.Join(root, "soloist")
	setup.BinDir = filepath.Join(setup.Dir, "bin")
	setup.Home = filepath.Join(root, "spotify-soloist")
	setup.TmpDir = t.TempDir()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	go setup.Run(ctx)

	srv, _, _ := newServerSrv(t)
	srv.AttachForTest(func(a *web.Attached) { a.Spotify.Setup = setup })

	handler := srv.Handler()

	rec := do(t, handler, http.MethodPost, "/api/spotify/setup", `{"key":"e2e-k3y"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"downloading"`) {
		t.Fatalf("set key: %d %s", rec.Code, rec.Body)
	}

	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(rec.Body.String(), `"state":"ready"`) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)

		rec = do(t, handler, http.MethodGet, "/api/spotify/setup", "")
	}

	if !strings.Contains(rec.Body.String(), `"build":"soloist 2.1.1.31 build 100 (20270101) fake"`) {
		t.Fatalf("status: %s", rec.Body)
	}

	key, err := os.ReadFile(filepath.Join(setup.Home, "key"))
	if err != nil || string(key) != "e2e-k3y\n" || restarts.Load() != 1 {
		t.Fatalf("the player got %q (%v), restarts %d", key, err, restarts.Load())
	}
}
