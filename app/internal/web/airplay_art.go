// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import "net/http"

// airplayCover serves the cover of the AirPlay track that /api/now's art names. The
// picture lives in a file soundtapd keeps; this only hands it over.
func (s *Server) airplayCover(w http.ResponseWriter, r *http.Request) {
	if s.airplayArt == nil {
		http.NotFound(w, r)

		return
	}

	s.airplayArt.ServeHTTP(w, r)
}
