// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package airplayart_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/airplayart"
)

func jpeg(fill byte, size int) []byte {
	return append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte{fill}, size)...)
}

func get(store *airplayart.Store, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	store.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, http.NoBody))

	return rec
}

func TestPutServesTheCoverFromItsFile(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "art")
	store := airplayart.New(file)
	pic := jpeg(7, 200_000)

	addr, ok := store.Put(pic)
	if !ok || !strings.HasPrefix(addr, airplayart.Path+"?v=") {
		t.Fatalf("Put = %q, %v", addr, ok)
	}

	onDisk, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(onDisk, pic) {
		t.Fatalf("file holds the cover: %v", err)
	}

	rec := get(store, addr)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" ||
		!bytes.Equal(rec.Body.Bytes(), pic) || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("serve = %d %v", rec.Code, rec.Header())
	}

	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("no nosniff")
	}
}

func TestPutNamesEachPictureAndKeepsOnlyOne(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := airplayart.New(filepath.Join(dir, "art"))
	first, _ := store.Put(jpeg(1, 100))
	again, _ := store.Put(jpeg(1, 100))
	second, _ := store.Put(jpeg(2, 100))

	if first != again || first == second {
		t.Fatalf("addresses: %q %q %q", first, again, second)
	}

	if get(store, first).Code != http.StatusNotFound {
		t.Fatal("the replaced cover is still served")
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("%d files, want 1", len(entries))
	}
}

func TestPutRefusesWhatIsNotAPictureOrTooBig(t *testing.T) {
	t.Parallel()

	store := airplayart.New(filepath.Join(t.TempDir(), "art"))

	for name, data := range map[string][]byte{
		"empty": nil,
		"html":  []byte("<script>alert(1)</script>"),
		"svg":   []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"),
		"huge":  jpeg(0, airplayart.MaxBytes),
	} {
		if addr, ok := store.Put(data); ok {
			t.Errorf("%s accepted as %q", name, addr)
		}
	}

	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 1, 2, 3)
	if addr, ok := store.Put(png); !ok || get(store, addr).Header().Get("Content-Type") != "image/png" {
		t.Fatal("png refused")
	}
}

func TestClearAndNewDropTheCover(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "art")
	store := airplayart.New(file)
	addr, _ := store.Put(jpeg(3, 10))
	store.Clear()

	if get(store, addr).Code != http.StatusNotFound {
		t.Fatal("served after Clear")
	}

	_, err := os.Stat(file)
	if err == nil {
		t.Fatal("file left after Clear")
	}

	_, _ = store.Put(jpeg(3, 10))

	airplayart.New(file) // a restart: the old session is gone

	_, err = os.Stat(file)
	if err == nil {
		t.Fatal("file left after New")
	}
}

func TestServeWithoutVersionIsNotCachedForGood(t *testing.T) {
	t.Parallel()

	store := airplayart.New(filepath.Join(t.TempDir(), "art"))
	_, _ = store.Put(jpeg(4, 10))

	rec := get(store, airplayart.Path)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestNewRemovesALeftoverTempFile(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "art")

	err := os.WriteFile(file+".tmp", []byte("half"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	airplayart.New(file)

	_, err = os.Stat(file + ".tmp")
	if err == nil {
		t.Fatal("temp file left by a crashed write")
	}
}
