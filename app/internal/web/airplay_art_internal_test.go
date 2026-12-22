// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stein155/soundtap/app/internal/airplayart"
)

func TestAirplayCoverIsServedFromTheStore(t *testing.T) {
	t.Parallel()

	store := airplayart.New(filepath.Join(t.TempDir(), "art"))
	addr, ok := store.Put([]byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3})

	if !ok {
		t.Fatal("store refused the cover")
	}

	srv := testServer()
	srv.airplayArt = store
	rec := httptest.NewRecorder()
	srv.airplayCover(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, addr, nil))

	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() != 7 {
		t.Fatalf("%d %q %d bytes", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
}

func TestAirplayCoverWithoutAStoreIs404(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	testServer().airplayCover(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, airplayart.Path, nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}
