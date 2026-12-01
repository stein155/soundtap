// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// fallbackManifest stands in when the embedded UI has no manifest (a build without the
// frontend); the real one is frontend/public/manifest.webmanifest.
const fallbackManifest = `{"name":"SoundTap","short_name":"SoundTap","id":"/","start_url":"/","scope":"/",` +
	`"display":"standalone","icons":[{"src":"/icon-192.png","sizes":"192x192","type":"image/png"},` +
	`{"src":"/icon-512.png","sizes":"512x512","type":"image/png"}]}`

const manifestInfoTimeout = time.Second

// manifest serves the web app manifest with this speaker's own name, so several speakers
// installed side by side get different labels ("Keuken" on the home screen and in the
// task switcher, "Keuken · SoundTap" as the full name). The built UI's manifest is the base
// (icons, colours, scope); only the names are replaced. A speaker that does not answer
// in time keeps the generic name rather than delaying the install prompt.
func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	base, err := distFS.ReadFile("dist/manifest.webmanifest")
	if err != nil {
		base = []byte(fallbackManifest)
	}

	var doc map[string]any

	err = json.Unmarshal(base, &doc)
	if err != nil {
		s.fail(w, "manifest unreadable", err)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), manifestInfoTimeout)
	defer cancel()

	info, err := s.backend.Info(ctx)
	if err == nil && info.Name != "" {
		doc["name"] = info.Name + " · SoundTap"
		doc["short_name"] = info.Name
	}

	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-store")

	err = json.NewEncoder(w).Encode(doc)
	if err != nil {
		s.log.Debug("manifest write failed", "err", err)
	}
}
