// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

package soloist

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
)

const testKey = "test-key-0123456789abcdef"

// fakeSoloist stands in for Spotify's program, which is never in the repository: it
// names its build and stores what setup-api-key reads on stdin in its data directory.
func fakeSoloist(build int) string {
	return `#!/bin/sh
case "$1" in
--version) echo "soloist 2.1.1.31 build ` + strconv.Itoa(build) + ` (20270101) fake"; exit 0 ;;
setup-api-key) mkdir -p "$3" && cat > "$3/key"; exit 0 ;;
esac
exit 1
`
}

// member is one entry of a test archive.
type member struct {
	name, body, link string
	kind             byte
}

const top = "soloist_release_arm32/"

func file(name, body string) member {
	return member{name: name, body: body, link: "", kind: tar.TypeReg}
}

func node(name, link string, kind byte) member {
	return member{name: name, body: "", link: link, kind: kind}
}

// program is Spotify's archive as it comes: everything in one directory.
func program(build int) []member {
	return []member{node(top, "", tar.TypeDir), file(top+"soloist", fakeSoloist(build)), file(top+"LICENSE", "terms")}
}

// newer is a build past program(100), another archive under another ETag.
func newer(build int) []member { return append(program(build), file(top+"NOTICE", "")) }

func archiveOf(t *testing.T, members []member) []byte {
	t.Helper()

	var buf bytes.Buffer

	zipped := gzip.NewWriter(&buf)
	writer := tar.NewWriter(zipped)

	for _, each := range members {
		header := &tar.Header{
			Name: each.name, Linkname: each.link, Typeflag: each.kind, Mode: 0o755, Size: int64(len(each.body)),
		}

		err := writer.WriteHeader(header)
		if err == nil && each.kind == tar.TypeReg {
			_, err = io.WriteString(writer, each.body)
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	if writer.Close() != nil || zipped.Close() != nil {
		t.Fatal("close archive")
	}

	return buf.Bytes()
}

// spotifyCDN serves one archive under an ETag, and answers a matching If-None-Match
// with 304 as a CDN does.
type spotifyCDN struct {
	mu       sync.Mutex
	archive  []byte
	requests int
}

func (c *spotifyCDN) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.requests++
	etag := fmt.Sprintf(`"%x"`, len(c.archive))

	if req.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)

		return
	}

	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Length", strconv.Itoa(len(c.archive)))
	_, _ = w.Write(c.archive)
}

func (c *spotifyCDN) serve(archive []byte) {
	c.mu.Lock()
	c.archive = archive
	c.mu.Unlock()
}

type setupRig struct {
	setup    *Setup
	cdn      *spotifyCDN
	restarts atomic.Int32
	stops    atomic.Int32
	playing  atomic.Bool
}

func newRig(t *testing.T, archive []byte) *setupRig {
	t.Helper()

	rig := &setupRig{cdn: &spotifyCDN{archive: archive}}
	server := httptest.NewTLSServer(rig.cdn)
	t.Cleanup(server.Close)

	root := t.TempDir()
	hooks := Hooks{
		Restart:    func() { rig.restarts.Add(1) },
		Stop:       func() { rig.stops.Add(1) },
		Playing:    rig.playing.Load,
		Connected:  nil,
		KeyRefused: nil,
	}
	rig.setup = New(hooks, server.Client(), nil, slog.New(slog.DiscardHandler))
	rig.setup.URL = server.URL + "/soloist_release_arm32.tar.gz"
	rig.setup.Dir = filepath.Join(root, "soundtap", "soloist")
	rig.setup.BinDir = filepath.Join(rig.setup.Dir, "bin")
	rig.setup.Home = filepath.Join(root, "spotify", "soloist")
	rig.setup.TmpDir = t.TempDir()
	rig.setup.Free = func(string) (int64, error) { return 1 << 30, nil }

	return rig
}

// installed sets the key and lets the loop's first look install the program.
func (rig *setupRig) installed(t *testing.T) {
	t.Helper()

	err := rig.setup.SetKey(t.Context(), testKey)
	if err != nil {
		t.Fatal(err)
	}

	if got := rig.setup.Status().State; got != StateDownloading {
		t.Fatalf("state after the key, before the program: %s, want %s", got, StateDownloading)
	}

	<-rig.setup.kick

	if wait := rig.setup.check(t.Context()); wait != checkEvery {
		t.Fatalf("first install: %+v", rig.setup.Status())
	}
}

func TestAKeyInstallsTheProgramAndHandsItTheKey(t *testing.T) {
	t.Parallel()

	rig := newRig(t, archiveOf(t, program(100)))
	rig.installed(t)

	status := rig.setup.Status()
	if status.State != StateReady || status.Build != "soloist 2.1.1.31 build 100 (20270101) fake" {
		t.Fatalf("status %+v", status)
	}

	key, err := os.ReadFile(filepath.Join(rig.setup.Home, "key"))
	if err != nil || string(key) != testKey+"\n" {
		t.Fatalf("key in the data directory: %q, %v", key, err)
	}

	_, err = os.Stat(filepath.Join(rig.setup.BinDir, "LICENSE"))
	if err != nil {
		t.Errorf("the archive's directory was not stripped: %v", err)
	}

	if rig.restarts.Load() != 1 || rig.stops.Load() != 1 {
		t.Errorf("restarts %d, stops %d; want 1 and 1", rig.restarts.Load(), rig.stops.Load())
	}
}

func TestANewKeyGoesToTheInstalledProgram(t *testing.T) {
	t.Parallel()

	rig := newRig(t, archiveOf(t, program(100)))
	rig.installed(t)

	err := rig.setup.SetKey(t.Context(), " other-key \n")
	if err != nil {
		t.Fatal(err)
	}

	key, _ := os.ReadFile(filepath.Join(rig.setup.Home, "key"))
	if string(key) != "other-key\n" || rig.restarts.Load() != 2 {
		t.Fatalf("key %q, restarts %d", key, rig.restarts.Load())
	}
}

func TestTheSameBuildIsNotFetchedAgain(t *testing.T) {
	t.Parallel()

	rig := newRig(t, archiveOf(t, program(100)))
	rig.installed(t)

	if wait := rig.setup.check(t.Context()); wait != checkEvery {
		t.Fatalf("daily look: %+v", rig.setup.Status())
	}

	if rig.cdn.requests != 2 || rig.restarts.Load() != 1 {
		t.Fatalf("requests %d, restarts %d; want 2 and 1 (a 304)", rig.cdn.requests, rig.restarts.Load())
	}
}

func TestANewerBuildWaitsUntilSpotifyStops(t *testing.T) {
	t.Parallel()

	rig := newRig(t, archiveOf(t, program(100)))
	rig.installed(t)
	rig.cdn.serve(archiveOf(t, newer(200)))
	rig.playing.Store(true)

	if wait := rig.setup.check(t.Context()); wait != playingRetry || rig.cdn.requests != 1 {
		t.Fatalf("while playing: wait %v, requests %d", wait, rig.cdn.requests)
	}

	rig.playing.Store(false)
	rig.setup.check(t.Context())

	if build := rig.setup.Status().Build; build != "soloist 2.1.1.31 build 200 (20270101) fake" {
		t.Fatalf("after playing: %s", build)
	}
}

func TestAnExpiredBuildIsReplacedOnlyByANewerOne(t *testing.T) {
	t.Parallel()

	rig := newRig(t, archiveOf(t, program(100)))
	rig.installed(t)
	rig.playing.Store(true) // the stopped program cannot play; an expiry never waits

	rig.setup.Expired()
	<-rig.setup.kick

	if wait := rig.setup.check(t.Context()); wait != retryEvery {
		t.Fatal("the same expired build counted as installed")
	}

	if status := rig.setup.Status(); status.State != StateFailed || status.Reason != ReasonExpired {
		t.Fatalf("status %+v", status)
	}

	rig.cdn.serve(archiveOf(t, newer(101)))

	if wait := rig.setup.check(t.Context()); wait != checkEvery {
		t.Fatalf("newer build after expiry: %+v", rig.setup.Status())
	}

	if status := rig.setup.Status(); status.State != StateReady || rig.restarts.Load() != 2 {
		t.Fatalf("status %+v, restarts %d", status, rig.restarts.Load())
	}
}

func TestAnUnsafeArchiveLeavesTheProgramAlone(t *testing.T) {
	t.Parallel()

	good := program(200)
	cases := map[string][]member{
		"climbs out": append(good, file("../evil", "x")),
		"absolute":   append(good, file("/etc/evil", "x")),
		"link out":   append(good, node(top+"l", "../etc", tar.TypeSymlink)),
		"link root":  append(good, node(top+"l", "/etc/passwd", tar.TypeSymlink)),
		"hard link":  append(good, node(top+"h", "soloist", tar.TypeLink)),
		"device":     append(good, node(top+"d", "", tar.TypeChar)),
		"no program": good[2:],
		"not gzip":   nil,
	}

	for name, members := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rig := newRig(t, archiveOf(t, program(100)))
			rig.installed(t)

			archive := []byte("<html>not found</html>")
			if members != nil {
				archive = archiveOf(t, members)
			}

			rig.cdn.serve(archive)

			if wait := rig.setup.check(t.Context()); wait != retryEvery {
				t.Fatal("installed")
			}

			// The old program runs on: the owner sees it ready, the log sees why.
			status := rig.setup.Status()
			if rig.setup.status.Reason != ReasonArchive || status.State != StateReady || status.Build == "" {
				t.Errorf("status %+v, reason %s", status, rig.setup.status.Reason)
			}

			if rig.stops.Load() != 1 {
				t.Error("stopped Soloist for a bad archive")
			}
		})
	}
}

func TestNoRoomFetchesNothing(t *testing.T) {
	t.Parallel()

	rig := newRig(t, archiveOf(t, program(100)))
	rig.setup.Free = func(string) (int64, error) { return 1 << 20, nil }

	err := rig.setup.SetKey(t.Context(), testKey)
	if err != nil {
		t.Fatal(err)
	}

	rig.setup.check(t.Context())

	if status := rig.setup.Status(); status.State != StateFailed || status.Reason != ReasonSpace {
		t.Fatalf("status %+v", status)
	}
}

func TestRemoveTakesKeyProgramAndSession(t *testing.T) {
	t.Parallel()

	rig := newRig(t, archiveOf(t, program(100)))
	rig.installed(t)

	err := rig.setup.Remove(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{rig.setup.Dir, rig.setup.Home} {
		_, err := os.Stat(dir)
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left: %v", dir, err)
		}
	}

	if status := rig.setup.Status(); status.State != StateNoKey || status.Build != "" {
		t.Errorf("status %+v", status)
	}
}

func TestOnlyAKeyOfSoloistsFormIsStored(t *testing.T) {
	t.Parallel()

	rig := newRig(t, nil)
	for _, key := range []string{"", "two words", "sleutel\u00e9", strings.Repeat("k", maxKey+1)} {
		err := rig.setup.SetKey(t.Context(), key)
		if !errors.Is(err, ErrKey) {
			t.Errorf("%q: %v", key, err)
		}
	}

	_, err := os.Stat(rig.setup.keyPath())
	if !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused key was stored")
	}
}

func TestAProgramJustWrittenIsStartedAgainWhileBusy(t *testing.T) {
	t.Parallel()

	tries := 0

	out, err := started(t.Context(), func() (*exec.Cmd, error) { return new(exec.Cmd), nil },
		func(*exec.Cmd) ([]byte, error) {
			tries++

			if tries < 3 {
				return nil, &fs.PathError{Op: "fork/exec", Path: "soloist", Err: syscall.ETXTBSY}
			}

			return []byte("ok"), nil
		})
	if err != nil || string(out) != "ok" || tries != 3 {
		t.Fatalf("%q %v after %d tries", out, err, tries)
	}
}
