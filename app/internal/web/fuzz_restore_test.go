// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"net/http"
	"testing"
)

// restoreSeeds are backup files as the speaker exports them and as it must refuse them.
func restoreSeeds() []string {
	const head = `{"kind":"soundtap-backup","version":1,`

	return []string{
		head + `"settings":{"name":"Woonkamer","language":"en","audio":{"volume":30,"bass":-2,"hasVolume":true,` +
			`"autoOff":20},"mqtt":{"enabled":true,"host":"broker.lan","port":1883,"baseTopic":"soundtap"},` +
			`"display":{"clockOff":false,"hour12":true,"timezone":"Europe/Amsterdam"},` +
			`"alarm":{"enabled":true,"time":"07:30","slot":1},` +
			`"alarms":[{"id":"a1","enabled":true,"time":"07:30","days":[1,2,3],"slot":2,"volume":20,` +
			`"fadeMinutes":5,"name":"Work","timezone":"Europe/Amsterdam"},` +
			`{"id":"a2","time":"23:59","days":[],"date":"2027-01-01",` +
			`"item":{"source":"TUNEIN","name":"538","location":"s6712","art":""}}],` +
			`"sourceNames":[{"source":"AUX","account":"AUX","name":"Record player"}],` +
			`"channel":"left","auxName":"TV","crashReports":true},` +
			`"presets":[{"slot":1,"stationId":"s111","name":"One","logo":"http://cdn.example.org/1.png"},` +
			`{"slot":2,"stationId":"","source":"UPNP","type":"track",` +
			`"location":"http://192.168.1.5/a.mp3","name":"NAS"},` +
			`{"slot":3,"stationId":"","source":"PODCAST",` +
			`"location":"new:https://feeds.example.org/a","name":"Show"}],` +
			`"favorites":[{"source":"TUNEIN","name":"538","location":"s6712","art":""}],` +
			`"podcasts":{"shows":[{"feed":"https://feeds.example.org/a","name":"A","updated":5}],` +
			`"progress":[{"feed":"https://feeds.example.org/a","id":"1","positionMs":1000,"updated":6}]},` +
			`"scenes":[{"id":"a1","name":"Radio","item":{"source":"TUNEIN","name":"538","location":"s6712","art":""},` +
			`"rooms":[{"id":"KITCHEN","name":"Kitchen","volume":10}]}],` +
			`"codecScript":{"name":"x","data":"AAAA"},"note":""}`,
		head + `"presets":[{"slot":9,"stationId":"s1"}]}`,
		head + `"presets":[{"slot":1,"stationId":"s1"},{"slot":1,"stationId":"s2"}]}`,
		head + `"presets":[{"slot":1,"stationId":"../../etc/passwd"}]}`,
		head + `"settings":{"language":"klingon-ish!"}}`,
		head + `"settings":{"audio":{"volume":101,"hasVolume":true}}}`,
		head + `"settings":{"mqtt":{"enabled":true,"host":"broker.lan","port":70000}}}`,
		head + `"settings":{"display":{"timezone":"../../etc/passwd"}}}`,
		head + `"scenes":[{"id":"../x","name":"","rooms":[]}]}`,
		`{"kind":"soundtap-backup","version":99}`,
		`{"kind":"something-else","version":1}`,
		`[]`,
		`nope`,
	}
}

// FuzzRestore is the file an owner uploads to POST /api/restore. A file is taken whole or
// refused whole: the route answers 200 or says what is wrong with the request, never that
// it got halfway. After a file that was taken, the speaker's own export is a file it takes.
// `go test` runs the seeds; `go test -fuzz=FuzzRestore ./internal/web` searches further.
func FuzzRestore(f *testing.F) {
	for _, seed := range restoreSeeds() {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		handler, _ := newServer(t)

		rec := do(t, handler, http.MethodPost, "/api/restore", string(data))
		switch rec.Code {
		case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
			return
		case http.StatusOK:
		default:
			t.Fatalf("restore answered %d: %s", rec.Code, rec.Body)
		}

		saved := do(t, handler, http.MethodGet, "/api/backup", "")
		if saved.Code != http.StatusOK {
			t.Fatalf("backup after a restore answered %d: %s", saved.Code, saved.Body)
		}

		rec = do(t, handler, http.MethodPost, "/api/restore", saved.Body.String())
		if rec.Code != http.StatusOK {
			t.Fatalf("the speaker's own backup was refused with %d %s:\n%s", rec.Code, rec.Body, saved.Body)
		}
	})
}
