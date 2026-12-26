// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// Add speaker lists what the search found in the same order every time: by name, and two of
// the same name by id. A household with several speakers on Bose's software saw them shuffle
// with every search.
func TestStockListByName(t *testing.T) {
	t.Parallel()

	var server Server

	server.stock.found = map[string]stockSpeaker{}
	for _, peer := range []stockSpeaker{
		{ID: "A0F6FD000006", Name: "Zolder", Model: "SoundTouch 10"},
		{ID: "A0F6FD000005", Name: "Keuken", Model: "SoundTouch 20"},
		{ID: "A0F6FD000004", Name: "Badkamer", Model: "SoundTouch 10"},
		{ID: "A0F6FD000003", Name: "Keuken", Model: "SoundTouch 10"},
		{ID: "A0F6FD000002", Name: "Eetkamer", Model: "SoundTouch 30"},
		{ID: "A0F6FD000001", Name: "Woonkamer", Model: "SoundTouch 300"},
	} {
		server.stock.found[peer.ID] = peer
	}

	server.stock.scanned = time.Now()
	want := []string{
		"Badkamer A0F6FD000004", "Eetkamer A0F6FD000002", "Keuken A0F6FD000003",
		"Keuken A0F6FD000005", "Woonkamer A0F6FD000001", "Zolder A0F6FD000006",
	}

	for range 20 {
		rec := httptest.NewRecorder()
		server.stockList(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/stock", http.NoBody))

		var list []stockSpeaker

		err := json.Unmarshal(rec.Body.Bytes(), &list)
		if err != nil {
			t.Fatal(err)
		}

		got := make([]string, 0, len(list))
		for _, peer := range list {
			got = append(got, peer.Name+" "+peer.ID)
		}

		if !slices.Equal(got, want) {
			t.Fatalf("listed %q, want %q", got, want)
		}
	}
}
