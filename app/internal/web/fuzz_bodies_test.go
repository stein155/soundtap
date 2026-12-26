// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"context"
	"net"
	"net/http"
	"testing"
)

// bodyRoute is a route that takes a JSON body, with a body it takes as a seed.
type bodyRoute struct {
	method, path, seed string
}

// bodyRoutes are the routes whose bodies change what the speaker keeps or does.
//
//nolint:gochecknoglobals // a fixed list, only read
var bodyRoutes = []bodyRoute{
	{http.MethodPost, "/api/sleep", `{"minutes":30}`},
	{http.MethodPost, "/api/volume", `{"volume":20}`},
	{http.MethodPost, "/api/mute", `{"muted":true}`},
	{
		http.MethodPut, "/api/settings",
		`{"name":"Zolder","maxVolume":80,"bass":-2,"autoOff":20,"display":{"timezone":"Europe/Amsterdam"},` +
			`"mqtt":{"enabled":false,"host":"broker.lan","port":1883}}`,
	},
	{http.MethodPut, "/api/presets/1", `{"stationId":"s6712","name":"538","logo":"http://cdn.example.org/a.png"}`},
	{http.MethodPost, "/api/presets/move", `{"from":1,"to":2}`},
	{http.MethodPost, "/api/favorites", `{"source":"TUNEIN","name":"538","location":"s6712","art":""}`},
	{http.MethodDelete, "/api/favorites", `{"source":"TUNEIN","location":"s6712"}`},
	{http.MethodDelete, "/api/podcasts", `{"feed":"https://feeds.example.org/a"}`},
	{
		http.MethodPost, "/api/podcasts/merge",
		`{"shows":[{"feed":"https://feeds.example.org/a","name":"A","updated":5}]}`,
	},
	{
		http.MethodPost, "/api/alarms",
		`{"enabled":true,"time":"07:30","days":[1,2],"slot":1,"volume":20,"fadeMinutes":5,` +
			`"timezone":"Europe/Amsterdam"}`,
	},
	{http.MethodPut, "/api/alarms/a1", `{"enabled":false,"time":"23:59","date":"2027-01-01"}`},
	{
		http.MethodPost, "/api/scenes",
		`{"name":"Radio","item":{"source":"TUNEIN","name":"538","location":"s6712"},` +
			`"rooms":[{"id":"KITCHEN","name":"Kitchen","volume":10}]}`,
	},
	{http.MethodPost, "/api/scenes/sync", `{"scenes":[{"id":"a1","name":"Radio","rooms":[]}],"deleted":[]}`},
	{http.MethodPut, "/api/channel", `{"channel":"left"}`},
	{http.MethodPut, "/api/soundbar/tone", `{"bass":2,"treble":-1}`},
	{http.MethodPut, "/api/soundbar/lip-sync", `{"ms":40}`},
	{http.MethodPut, "/api/multiroom/clients/airplay-001122334455/volume", `{"percent":30,"muted":false}`},
	{http.MethodPut, "/api/multiroom/clients/airplay-001122334455/membership", `{"member":true}`},
	{http.MethodPut, "/api/multiroom/clients/cast-0123456789abcdef0123456789abcdef/delay", `{"delayMs":120}`},
	{http.MethodPost, "/api/bluetooth/volume", `{"addr":"00:11:22:33:44:55","percent":30}`},
	{http.MethodPost, "/api/bluetooth/connected", `{"addr":"00:11:22:33:44:55","name":"Telefoon"}`},
	{http.MethodPost, "/api/wifi", `{"ssid":"Thuis","security":"wpa_or_wpa2","password":"geheim123"}`},
	{http.MethodPost, "/api/wifi/forget", `{"id":"0","ssid":"Thuis"}`},
	{http.MethodPost, "/api/setup", `{"confirm":true}`},
	{http.MethodPost, "/api/user-source", `{"source":"AUX","account":"AUX","name":"Platenspeler"}`},
	{http.MethodPost, "/api/position", `{"positionMs":1000,"durationMs":200000,"playing":true}`},
	{http.MethodPost, "/api/seek", `{"positionMs":1000}`},
	{http.MethodPost, "/api/key", `{"key":"PLAY"}`},
	{http.MethodPost, "/api/crash-report", `{"id":"c1","outcome":"dismissed"}`},
	{http.MethodPost, "/api/pair", `{"name":"Telefoon"}`},
}

// FuzzBodies sends a hostile body to one of bodyRoutes. The speaker answers it, never with
// 500, and whatever it took leaves it in a state its own backup restores again.
// A body may name a host (a station's own stream): looking it up fails here, as without network.
func FuzzBodies(f *testing.F) {
	resolver := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, net.UnknownNetworkError("none in this test")
	}}

	f.Cleanup(func() { net.DefaultResolver = resolver })

	for i, route := range bodyRoutes {
		f.Add(uint8(i), []byte(route.seed))
	}

	f.Fuzz(func(t *testing.T, pick uint8, body []byte) {
		route := bodyRoutes[int(pick)%len(bodyRoutes)]
		handler, _ := newServer(t)

		rec := do(t, handler, route.method, route.path, string(body))
		if rec.Code == http.StatusInternalServerError {
			t.Fatalf("%s %s %q answered %d: %s", route.method, route.path, body, rec.Code, rec.Body)
		}

		for _, path := range []string{"/api/settings", "/api/alarms", "/api/scenes", "/api/presets", "/api/sleep"} {
			if got := do(t, handler, http.MethodGet, path, ""); got.Code != http.StatusOK {
				t.Fatalf("after %s %s %q, GET %s answered %d: %s",
					route.method, route.path, body, path, got.Code, got.Body)
			}
		}

		saved := do(t, handler, http.MethodGet, "/api/backup", "")
		if saved.Code != http.StatusOK {
			t.Fatalf("after %s %s %q, backup answered %d: %s", route.method, route.path, body, saved.Code, saved.Body)
		}

		again, _ := newServer(t)
		if got := do(t, again, http.MethodPost, "/api/restore", saved.Body.String()); got.Code != http.StatusOK {
			t.Fatalf("after %s %s %q, the backup was refused with %d %s:\n%s",
				route.method, route.path, body, got.Code, got.Body, saved.Body)
		}
	})
}
