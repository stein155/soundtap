// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package airplayart keeps the cover of the track AirPlay plays: one image on disk, served
// from there. The sender hands the artwork over inside its now-playing list, and it can be
// a few hundred kilobytes; /api/now carries only the address, so a poll costs nothing and
// the speaker never holds more than the one picture, and that in a file rather than in RAM.
package airplayart

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

const (
	// MaxBytes is the biggest cover the store keeps. Senders scale artwork to a few hundred
	// kilobytes; anything bigger is dropped rather than written.
	MaxBytes = 2 << 20
	// Path is where soundtapd serves the current cover from.
	Path = "/api/airplay/art"

	versionBytes = 6 // bytes of the content hash in the address
	fileMode     = 0o600
	tmpSuffix    = ".tmp"
)

//nolint:gochecknoglobals // constant byte signatures
var (
	jpegMagic = []byte{0xff, 0xd8, 0xff}
	pngMagic  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
)

// Store is the one cover on disk and what names it.
type Store struct {
	file string

	mu      sync.Mutex
	version string // "" when there is no cover
	typ     string
}

// New returns a Store that keeps its picture in file. A cover left by an earlier run is
// removed: it belongs to a session that is gone.
func New(file string) *Store {
	_ = os.Remove(file)
	_ = os.Remove(file + tmpSuffix)

	return &Store{file: file, mu: sync.Mutex{}, version: "", typ: ""}
}

// kind is the media type of a JPEG or PNG, "" for anything else: a browser is only ever
// given a picture, never something it could run.
func kind(data []byte) string {
	switch {
	case bytes.HasPrefix(data, jpegMagic):
		return "image/jpeg"
	case bytes.HasPrefix(data, pngMagic):
		return "image/png"
	default:
		return ""
	}
}

// Put stores data as the current cover and returns the address that serves it, and whether
// it did. The address changes with the picture, so a browser keeps each one for good.
func (s *Store) Put(data []byte) (string, bool) {
	typ := kind(data)
	if typ == "" || len(data) > MaxBytes {
		return "", false
	}

	sum := sha256.Sum256(data)
	version := hex.EncodeToString(sum[:versionBytes])

	s.mu.Lock()
	defer s.mu.Unlock()

	if version != s.version {
		tmp := s.file + tmpSuffix

		err := os.WriteFile(tmp, data, fileMode)
		if err == nil {
			err = os.Rename(tmp, s.file)
		}

		if err != nil {
			_ = os.Remove(tmp)

			return "", false
		}

		s.version, s.typ = version, typ
	}

	return Path + "?v=" + version, true
}

// Clear drops the cover: the session it belonged to is over.
func (s *Store) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.version != "" {
		_ = os.Remove(s.file)
		s.version, s.typ = "", ""
	}
}

// ServeHTTP answers with the current cover, streamed from its file, or 404 when there is
// none or the address names an older one.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	want := r.URL.Query().Get("v")

	// Version, type, open and stat under one lock: a Put between them would serve the new
	// picture under the old address, cached for good.
	s.mu.Lock()
	version, typ := s.version, s.typ

	var (
		file *os.File
		info os.FileInfo
		err  error
	)

	if version != "" && (want == "" || want == version) {
		file, err = os.Open(filepath.Clean(s.file))
		if err == nil {
			info, err = file.Stat()
		}
	}

	s.mu.Unlock()

	if file != nil {
		defer file.Close()
	}

	if file == nil || err != nil {
		http.NotFound(w, r)

		return
	}

	header := w.Header()
	header.Set("Content-Type", typ)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	// An address names one picture for good; one without it must be asked again.
	if want != "" {
		header.Set("Cache-Control", "private, max-age=86400, immutable")
	} else {
		header.Set("Cache-Control", "no-store")
	}

	http.ServeContent(w, r, "", info.ModTime(), file)
}
