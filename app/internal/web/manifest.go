// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"net/http"
)

// fallbackManifest stands in when the embedded UI has no manifest (a build without the
// frontend); the real one is frontend/public/manifest.webmanifest.
const fallbackManifest = `{"name":"SoundTap","short_name":"SoundTap","id":"/","start_url":"/","scope":"/",` +
	`"display":"standalone","icons":[{"src":"/icon-192.png","sizes":"192x192","type":"image/png"},` +
	`{"src":"/icon-512.png","sizes":"512x512","type":"image/png"}]}`

// manifest serves the web app manifest as built. Its name stays "SoundTap" whatever the
// speaker is called: it is what a phone offers as the home-screen label.
func (s *Server) manifest(w http.ResponseWriter, _ *http.Request) {
	doc, err := distFS.ReadFile("dist/manifest.webmanifest")
	if err != nil {
		doc = []byte(fallbackManifest)
	}

	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-store")

	_, err = w.Write(doc)
	if err != nil {
		s.log.Debug("manifest write failed", "err", err)
	}
}
