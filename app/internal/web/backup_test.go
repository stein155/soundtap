// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/favorites"
	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/web"
)

// exported is the subset of the backup file the tests assert on.
type exported struct {
	Kind     string           `json:"kind"`
	Version  int              `json:"version"`
	Settings exportedSettings `json:"settings"`
	Presets  []exportedPreset `json:"presets"`
}

// exportedSettings is the part of a backup's settings the tests assert on.
type exportedSettings struct {
	Name     string         `json:"name"`
	Language string         `json:"language"`
	MQTT     map[string]any `json:"mqtt"`
}

// exportedPreset is the part of a backup's preset the tests assert on.
type exportedPreset struct {
	Slot      int    `json:"slot"`
	StationID string `json:"stationId"`
	Name      string `json:"name"`
}

// restoredSettings is the part of the settings a restore test reads back.
type restoredSettings struct {
	Alarm     map[string]any `json:"alarm"`
	Display   map[string]any `json:"display"`
	Multiroom map[string]any `json:"multiroom"`
}

// isTrue reports whether a decoded JSON value is the boolean true.
func isTrue(v any) bool {
	b, ok := v.(bool)

	return ok && b
}

// isFalse reports whether a decoded JSON value is the boolean false.
func isFalse(v any) bool {
	b, ok := v.(bool)

	return ok && !b
}

func TestBackupExportsPresetsAndSettings(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	if rec := do(t, handler, "PUT", "/api/presets/2", `{"stationId":"s12345","name":"Radio 2"}`); rec.Code != 200 {
		t.Fatalf("seed preset: %d %s", rec.Code, rec.Body)
	}

	if rec := do(t, handler, "PUT", "/api/settings", `{"name":"Keuken","language":"nl"}`); rec.Code != 200 {
		t.Fatalf("seed settings: %d %s", rec.Code, rec.Body)
	}

	rec := do(t, handler, "GET", "/api/backup", "")
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") {
		t.Errorf("Content-Disposition = %q, want an attachment", got)
	}

	var body exported
	decodeBody(t, rec, &body)

	if body.Kind != "soundtap-backup" || body.Version != 1 {
		t.Fatalf("kind/version = %q/%d", body.Kind, body.Version)
	}

	if body.Settings.Name != "Keuken" || body.Settings.Language != "nl" {
		t.Errorf("settings = %+v", body.Settings)
	}

	if len(body.Presets) != 1 || body.Presets[0].Slot != 2 || body.Presets[0].StationID != "s12345" {
		t.Fatalf("presets = %+v", body.Presets)
	}
	// A file that lands in a Downloads folder carries no credentials.
	if strings.Contains(strings.ToLower(rec.Body.String()), "password\"") {
		t.Errorf("backup carries a password field: %s", rec.Body)
	}
}

func TestRestoreRoundTripsAndClearsSlotsTheFileOmits(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	do(t, handler, "PUT", "/api/presets/1", `{"stationId":"s111","name":"One"}`)
	do(t, handler, "PUT", "/api/settings", `{"name":"Woonkamer","language":"en"}`)
	saved := do(t, handler, "GET", "/api/backup", "").Body.String()

	// Drift away from the backup: different preset slot, different name.
	do(t, handler, "DELETE", "/api/presets/1", "")
	do(t, handler, "PUT", "/api/presets/5", `{"stationId":"s555","name":"Five"}`)
	do(t, handler, "PUT", "/api/settings", `{"name":"Zolder","language":"de"}`)

	if rec := do(t, handler, "POST", "/api/restore", saved); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var body exported

	err := json.Unmarshal(do(t, handler, "GET", "/api/backup", "").Body.Bytes(), &body)
	if err != nil {
		t.Fatal(err)
	}

	if body.Settings.Name != "Woonkamer" || body.Settings.Language != "en" {
		t.Errorf("settings after restore = %+v", body.Settings)
	}

	if len(body.Presets) != 1 || body.Presets[0].Slot != 1 || body.Presets[0].StationID != "s111" {
		t.Fatalf("presets after restore = %+v, want only slot 1", body.Presets)
	}
}

// An earlier build's held key stored what played under the name it played by, unchecked, and
// its backup carries that preset as it was. The restore takes it under a name a preset holds,
// as a start does, rather than refusing the whole file for it.
func TestRestoreTakesAHeldPresetOfAnEarlierBuild(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	title := strings.Repeat("Symphony No. 9 ", 6)
	file := `{"kind":"soundtap-backup","version":1,"presets":[` +
		`{"slot":1,"stationId":"s111","source":"TUNEIN","name":"` + title + `"},` +
		`{"slot":2,"stationId":"s222","source":"TUNEIN","name":""}]}`

	if rec := do(t, handler, "POST", "/api/restore", file); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var body exported
	decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &body)

	want := []exportedPreset{
		{Slot: 1, StationID: "s111", Name: strings.TrimSpace(title[:64])},
		{Slot: 2, StationID: "s222", Name: "s222"},
	}
	if !slices.Equal(body.Presets, want) {
		t.Fatalf("presets after restore = %+v, want %+v", body.Presets, want)
	}
}

// A restore writes NAND and renames the speaker, so anything malformed must be
// refused whole — never applied up to the bad field.
func TestRestoreRejectsBadFiles(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"not a backup":      `{"kind":"something-else","version":1}`,
		"future version":    `{"kind":"soundtap-backup","version":99}`,
		"slot out of range": `{"kind":"soundtap-backup","version":1,"presets":[{"slot":9,"stationId":"s1"}]}`,
		"duplicate slot": `{"kind":"soundtap-backup","version":1,` +
			`"presets":[{"slot":1,"stationId":"s1"},{"slot":1,"stationId":"s2"}]}`,
		"bad station id": `{"kind":"soundtap-backup","version":1,` +
			`"presets":[{"slot":1,"stationId":"../../etc/passwd"}]}`,
		"bad language":     `{"kind":"soundtap-backup","version":1,"settings":{"language":"klingon-ish!"}}`,
		"control in name":  "{\"kind\":\"soundtap-backup\",\"version\":1,\"settings\":{\"name\":\"bad\\u0007name\"}}",
		"not json":         `nope`,
		"autoOff too long": `{"kind":"soundtap-backup","version":1,"settings":{"audio":{"autoOff":10081}}}`,
		"volume over 100": `{"kind":"soundtap-backup","version":1,` +
			`"settings":{"audio":{"volume":101,"hasVolume":true}}}`,
		"mqtt port": `{"kind":"soundtap-backup","version":1,` +
			`"settings":{"mqtt":{"enabled":true,"host":"broker.lan","port":70000}}}`,
		"mqtt on, no host": `{"kind":"soundtap-backup","version":1,"settings":{"mqtt":{"enabled":true}}}`,
		"mqtt host":        `{"kind":"soundtap-backup","version":1,"settings":{"mqtt":{"host":"broker lan"}}}`,
		"mqtt base topic":  `{"kind":"soundtap-backup","version":1,"settings":{"mqtt":{"baseTopic":"soundtap/#"}}}`,
		"mqtt prefix": `{"kind":"soundtap-backup","version":1,` +
			`"settings":{"mqtt":{"discoveryPrefix":"homeassistant/"}}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			handler, _ := newServer(t)
			do(t, handler, "PUT", "/api/presets/3", `{"stationId":"s333","name":"Three"}`)

			if rec := do(t, handler, "POST", "/api/restore", body); rec.Code != 400 {
				t.Fatalf("status = %d, want 400 (%s)", rec.Code, rec.Body)
			}

			var after exported
			decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &after)

			if len(after.Presets) != 1 || after.Presets[0].Slot != 3 {
				t.Fatalf("a refused restore changed the presets: %+v", after.Presets)
			}
		})
	}
}

func TestMovePresetSwapsSlots(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	do(t, handler, "PUT", "/api/presets/1", `{"stationId":"s111","name":"One"}`)
	do(t, handler, "PUT", "/api/presets/4", `{"stationId":"s444","name":"Four"}`)

	if rec := do(t, handler, "POST", "/api/presets/move", `{"from":1,"to":4}`); rec.Code != 200 {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}

	var b exported
	decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &b)

	got := map[int]string{}
	for _, p := range b.Presets {
		got[p.Slot] = p.StationID
	}

	if got[1] != "s444" || got[4] != "s111" {
		t.Fatalf("after swap = %+v", got)
	}
}

// Moving onto an empty slot moves rather than duplicates: the source must end empty.
func TestMovePresetToAnEmptySlot(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	do(t, handler, "PUT", "/api/presets/2", `{"stationId":"s222","name":"Two"}`)

	if rec := do(t, handler, "POST", "/api/presets/move", `{"from":2,"to":6}`); rec.Code != 200 {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}

	var b exported
	decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &b)

	if len(b.Presets) != 1 || b.Presets[0].Slot != 6 || b.Presets[0].StationID != "s222" {
		t.Fatalf("presets = %+v, want only slot 6", b.Presets)
	}
}

func TestMovePresetRejectsBadSlots(t *testing.T) {
	t.Parallel()

	h, _ := newServer(t)
	do(t, h, "PUT", "/api/presets/1", `{"stationId":"s111","name":"One"}`)

	for _, body := range []string{`{"from":0,"to":3}`, `{"from":1,"to":7}`, `{"from":2,"to":3}`} {
		if rec := do(t, h, "POST", "/api/presets/move", body); rec.Code != 400 {
			t.Errorf("%s gave %d, want 400", body, rec.Code)
		}
	}
}

// A Spotify preset is a URI and nothing else, and survives a backup round trip.
func TestSpotifyPresetStoresAndRoundTrips(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	const uri = "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M"

	for _, bad := range []string{
		`{"source":"SPOTIFY","location":"spotify:show:37i9dQZF1DXcBWIGoYBM5M"}`,
		`{"source":"SPOTIFY","location":"https://x"}`,
	} {
		if rec := do(t, handler, "PUT", "/api/presets/4", bad); rec.Code != 400 {
			t.Errorf("PUT %s = %d, want 400", bad, rec.Code)
		}
	}

	rec := do(t, handler, "PUT", "/api/presets/4", `{"source":"SPOTIFY","location":"`+uri+`","name":"Top Hits"}`)
	if rec.Code != 200 {
		t.Fatalf("store: %d %s", rec.Code, rec.Body)
	}

	saved := do(t, handler, "GET", "/api/backup", "").Body.String()
	do(t, handler, "DELETE", "/api/presets/4", "")

	if rec := do(t, handler, "POST", "/api/restore", saved); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	list := do(t, handler, "GET", "/api/presets", "").Body.String()
	if !strings.Contains(list, `"source":"SPOTIFY"`) || !strings.Contains(list, uri) {
		t.Fatalf("presets after restore = %s", list)
	}
}

// The alarm, the standby screen and the multiroom choices are part of a backup too, and a
// restored volume reaches the speaker itself, not just the settings file.
func TestRestoreBringsBackAlarmDisplayMultiroomAndVolume(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	do(
		t,
		handler,
		"PUT",
		"/api/settings",
		`{"alarm":{"enabled":true,"time":"06:45","slot":3},`+
			`"display":{"clockOff":true,"hour12":true},"multiroom":{"keepGroups":false,"syncVolume":true}}`,
	)

	saved := strings.Replace(do(t, handler, "GET", "/api/backup", "").Body.String(),
		`"audio":{"volume":0,"bass":0,"hasVolume":false`, `"audio":{"volume":17,"bass":-3,"hasVolume":true`, 1)
	if !strings.Contains(saved, `"volume":17`) {
		t.Fatalf("backup has an unexpected audio block: %s", saved)
	}

	do(
		t,
		handler,
		"PUT",
		"/api/settings",
		`{"alarm":{"enabled":false,"time":"09:00","slot":1},`+
			`"display":{"clockOff":true},"multiroom":{"keepGroups":true,"syncVolume":false}}`,
	)
	do(t, handler, "POST", "/api/volume", `{"volume":60}`)

	if rec := do(t, handler, "POST", "/api/restore", saved); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var body struct {
		Settings restoredSettings `json:"settings"`
	}
	decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &body)

	if body.Settings.Alarm["time"] != "06:45" ||
		!isTrue(body.Settings.Alarm["enabled"]) ||
		body.Settings.Alarm["slot"] != 3.0 {
		t.Errorf("alarm after restore = %v", body.Settings.Alarm)
	}

	if !isTrue(body.Settings.Display["hour12"]) {
		t.Errorf("display after restore = %v", body.Settings.Display)
	}

	if !isTrue(body.Settings.Multiroom["dissolveGroups"]) || !isTrue(body.Settings.Multiroom["syncVolume"]) {
		t.Errorf("multiroom after restore = %v", body.Settings.Multiroom)
	}

	var live struct {
		Volume int `json:"volume"`
	}
	decodeBody(t, do(t, handler, "GET", "/api/volume", ""), &live)

	if live.Volume != 17 {
		t.Errorf("live volume after restore = %d, want 17", live.Volume)
	}
}

// The channel a speaker plays and the name of its AUX input are settings too.
func TestRestoreBringsBackChannelAndAuxName(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()
	live := ""

	srv.AttachForTest(func(h *web.Attached) { h.Audio.Channel = func(c string) { live = c } })

	state := func() string {
		return do(t, handler, "GET", "/api/channel", "").Body.String() + do(
			t,
			handler,
			"GET",
			"/api/settings",
			"",
		).Body.String()
	}

	do(t, handler, "PUT", "/api/channel", `{"channel":"mono"}`)
	do(t, handler, "PUT", "/api/settings", `{"auxName":"Platenspeler"}`)
	saved := do(t, handler, "GET", "/api/backup", "").Body.String()
	older := strings.Replace(
		strings.Replace(saved, `"channel":"mono",`, "", 1),
		`"auxName":"Platenspeler"`,
		`"auxName":null`,
		1,
	)
	cleared := strings.Replace(
		strings.Replace(saved, `"channel":"mono"`, `"channel":""`, 1),
		`"auxName":"Platenspeler"`,
		`"auxName":""`,
		1,
	)

	do(t, handler, "PUT", "/api/channel", `{"channel":"left"}`)
	do(t, handler, "PUT", "/api/settings", `{"auxName":"TV"}`)
	// A file from before these were exported leaves both alone.
	if rec := do(t, handler, "POST", "/api/restore", older); rec.Code != 200 {
		t.Fatalf("restore older: %d %s", rec.Code, rec.Body)
	}

	if got := state(); !strings.Contains(got, `"channel":"left"`) ||
		!strings.Contains(got, `"auxName":"TV"`) ||
		live != "left" {
		t.Fatalf("after an older backup: live %q, %s", live, got)
	}

	if rec := do(t, handler, "POST", "/api/restore", saved); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	if got := state(); !strings.Contains(got, `"channel":"mono"`) ||
		!strings.Contains(got, `"auxName":"Platenspeler"`) ||
		live != "mono" {
		t.Fatalf("after restore: live %q, %s", live, got)
	}
	// Present and empty puts the defaults back.
	if rec := do(t, handler, "POST", "/api/restore", cleared); rec.Code != 200 {
		t.Fatalf("restore cleared: %d %s", rec.Code, rec.Body)
	}

	if got := state(); !strings.Contains(got, `"channel":"stereo"`) ||
		!strings.Contains(got, `"auxName":""`) ||
		live != "" {
		t.Fatalf("after a cleared backup: live %q, %s", live, got)
	}

	bad := strings.Replace(saved, `"channel":"mono"`, `"channel":"centre"`, 1)
	if rec := do(t, handler, "POST", "/api/restore", bad); rec.Code != 400 {
		t.Fatalf("restore of an unknown channel: %d, want 400", rec.Code)
	}
}

// A backup from before the maximum volume (alpha.50 and earlier) has no maxVolume: restoring
// it leaves the speaker's own, as with every setting a file predates. One that names it sets
// it, 0 included.
func TestRestoreOfAnOlderBackupKeepsTheMaximumVolume(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	maxVolume := func() int {
		var got struct {
			MaxVolume int `json:"maxVolume"`
		}
		decodeBody(t, do(t, handler, "GET", "/api/settings", ""), &got)

		return got.MaxVolume
	}

	do(t, handler, "PUT", "/api/settings", `{"maxVolume":40}`)
	saved := do(t, handler, "GET", "/api/backup", "").Body.String()
	older := strings.Replace(saved, `,"maxVolume":40`, "", 1)
	none := strings.Replace(saved, `"maxVolume":40`, `"maxVolume":0`, 1)

	if older == saved || none == saved {
		t.Fatalf("backup carries no maxVolume 40: %s", saved)
	}

	do(t, handler, "PUT", "/api/settings", `{"maxVolume":30}`)

	if rec := do(t, handler, "POST", "/api/restore", older); rec.Code != 200 {
		t.Fatalf("restore older: %d %s", rec.Code, rec.Body)
	}

	if got := maxVolume(); got != 30 {
		t.Fatalf("maxVolume after an older backup = %d, want the speaker's own 30", got)
	}

	rec := do(t, handler, "POST", "/api/volume", `{"volume":90}`)
	if !strings.Contains(rec.Body.String(), `"volume":30`) {
		t.Fatalf("volume 90 after an older backup: %d %s, want held to 30", rec.Code, rec.Body)
	}

	if rec := do(t, handler, "POST", "/api/restore", saved); rec.Code != 200 || maxVolume() != 40 {
		t.Fatalf("restore: %d %s, maxVolume %d, want 40", rec.Code, rec.Body, maxVolume())
	}

	if rec := do(t, handler, "POST", "/api/restore", none); rec.Code != 200 || maxVolume() != 0 {
		t.Fatalf("restore of none: %d %s, maxVolume %d, want 0", rec.Code, rec.Body, maxVolume())
	}
}

// Spotify's slider was shown 0 while muted: a raise from there unmutes, also to a level
// below the one stored for the unmute. The UI's own slider, shown the stored level, does not.
func TestSpotifyRaiseFromTheHeardZeroUnmutes(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t)
	do(t, handler, "POST", "/api/volume", `{"volume":33}`)
	spk.ApplyKey("MUTE")
	do(t, handler, "POST", "/api/volume", `{"volume":20}`)

	if !spk.Muted() {
		t.Fatal("the UI's lower level unmuted the speaker")
	}

	do(t, handler, "POST", "/api/volume", `{"volume":10,"source":"SPOTIFY"}`)

	if st := spk.StatusSnapshot(); st.Volume != 10 || st.Muted {
		t.Fatalf("after Spotify's raise to 10: %+v, want 10 unmuted", st)
	}
}

// A muted speaker reports the level it comes back to, and says it is muted.
func TestVolumeReportsMuteBesideTheLevel(t *testing.T) {
	t.Parallel()

	handler, sp := newServer(t)
	do(t, handler, "POST", "/api/volume", `{"volume":33}`)
	sp.ApplyKey("MUTE")

	var body struct {
		Volume int  `json:"volume"`
		Muted  bool `json:"muted"`
	}
	decodeBody(t, do(t, handler, "GET", "/api/volume", ""), &body)

	if body.Volume != 33 || !body.Muted {
		t.Fatalf("muted /api/volume = %+v, want level 33 muted", body)
	}

	do(t, handler, "POST", "/api/volume", `{"volume":34}`)
	decodeBody(t, do(t, handler, "GET", "/api/volume", ""), &body)

	if body.Volume != 34 || body.Muted {
		t.Fatalf("after a set /api/volume = %+v, want 34 unmuted", body)
	}
}

// A typo in a settings write is refused instead of silently ignored.
func TestPutSettingsRejectsUnknownFields(t *testing.T) {
	t.Parallel()

	h, _ := newServer(t)
	if rec := do(t, h, "PUT", "/api/settings", `{"nmae":"Keuken"}`); rec.Code != 400 {
		t.Fatalf("unknown field: %d %s", rec.Code, rec.Body)
	}
}

// A backup taken with no source names restores to none: a name added later must not
// survive the restore.
func TestRestoreClearsSourceNamesAddedAfterTheBackup(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	srv, _, _ := newServerAt(t, dir)
	srv.ReconfigureForTest(func(o *web.Options) { o.Speaker.UserSources = []string{"AUX"} })
	handler := srv.Handler()

	saved := do(t, handler, "GET", "/api/backup", "").Body.String()
	if !strings.Contains(saved, `"sourceNames":[]`) {
		t.Fatalf("backup does not carry an empty source-name list: %s", saved)
	}

	named := strings.Replace(
		saved,
		`"sourceNames":[]`,
		`"sourceNames":[{"source":"AUX","account":"AUX","name":"Turntable"}]`,
		1,
	)
	if rec := do(t, handler, "POST", "/api/restore", named); rec.Code != 200 {
		t.Fatalf("restore with a source name: %d %s", rec.Code, rec.Body)
	}

	if got := settings.Open(filepath.Join(dir, "settings.json")).Get().SourceNames; len(got) != 1 {
		t.Fatalf("source names after restoring one = %+v, want one", got)
	}

	if rec := do(t, handler, "POST", "/api/restore", saved); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	if got := settings.Open(filepath.Join(dir, "settings.json")).Get().SourceNames; len(got) != 0 {
		t.Fatalf("source names after restore = %+v, want none", got)
	}
}

// The settings API refuses a language its own backup restore would refuse, so every
// exported backup stays restorable.
func TestSettingsRefuseALanguageABackupCannotRestore(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "PUT", "/api/settings", `{"language":"not-a-language"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT bad language = %d, want 400", rec.Code)
	}

	if ok := do(t, handler, "PUT", "/api/settings", `{"language":"pt-BR"}`); ok.Code != http.StatusOK {
		t.Fatalf("PUT pt-BR = %d %s", ok.Code, ok.Body)
	}

	rec = do(t, handler, "POST", "/api/restore", do(t, handler, "GET", "/api/backup", "").Body.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("own backup refused: %d %s", rec.Code, rec.Body)
	}
}

// The Spotify and AirPlay switches survive a backup and restore.
func TestRestoreBringsBackIntegrations(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	do(t, handler, "PUT", "/api/settings", `{"integrations":{"spotify":false,"airplay":false}}`)
	saved := do(t, handler, "GET", "/api/backup", "").Body.String()
	do(t, handler, "PUT", "/api/settings", `{"integrations":{"spotify":true,"airplay":true}}`)

	if rec := do(t, handler, "POST", "/api/restore", saved); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var got struct {
		Integrations map[string]bool `json:"integrations"`
	}
	decodeBody(t, do(t, handler, "GET", "/api/settings", ""), &got)

	if got.Integrations["spotify"] || got.Integrations["airplay"] {
		t.Errorf("integrations after restore = %v, want both off", got.Integrations)
	}
}

// An address the speaker will not store says so, so the page can name the address as the
// problem instead of a generic refusal.
func TestPresetUnusableStreamAddressSaysSo(t *testing.T) {
	t.Parallel()

	h, _ := newServer(t)

	rec := do(t, h, "PUT", "/api/presets/2", `{"stationId":"http://127.0.0.1/stream","name":"Mine"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "stream address is not usable") {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body)
	}
}

func TestBackupCarriesFavorites(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	body := `{"source":"TUNEIN","name":"Radio 2","location":"s12345","art":""}`
	if rec := do(t, handler, "POST", "/api/favorites", body); rec.Code != 204 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}

	file := do(t, handler, "GET", "/api/backup", "").Body.String()
	if rec := do(t, handler, "DELETE", "/api/favorites", body); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}

	if rec := do(t, handler, "POST", "/api/restore", file); rec.Code >= 300 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	if got := do(t, handler, "GET", "/api/favorites", "").Body.String(); !strings.Contains(got, "s12345") {
		t.Fatalf("favorites after restore: %s", got)
	}
}

// fullBackup is file with its one favorite copied to the most a list may hold: what a
// speaker that saved favorites before the list offered one can export.
func fullBackup(t *testing.T, file string) string {
	t.Helper()

	var (
		doc  map[string]json.RawMessage
		favs []favorites.Entry
	)

	err := json.Unmarshal([]byte(file), &doc)
	if err != nil {
		t.Fatal(err)
	}

	err = json.Unmarshal(doc["favorites"], &favs)
	if err != nil || len(favs) != 1 {
		t.Fatalf("export holds %d favorites, err %v", len(favs), err)
	}

	full := make([]favorites.Entry, favorites.MaxStored)
	for i := range full {
		full[i] = favs[0]
		full[i].Name = fmt.Sprintf("Radio %d", i)
		full[i].Location = fmt.Sprintf("s%d", i+1)
	}

	encode := func(value any) []byte {
		var out strings.Builder

		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false) // as the export

		err := enc.Encode(value)
		if err != nil {
			t.Fatal(err)
		}

		return []byte(strings.TrimSpace(out.String()))
	}
	doc["favorites"] = encode(full)

	return string(encode(doc))
}

// A full list of favorites with long logo addresses is a valid export, so it must restore.
func TestRestoreTakesTheLargestValidBackup(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	art := "https://example.org/?" + strings.Repeat("a&\\\"", 675) // a quote per unit: the export escapes it

	body := `{"source":"TUNEIN","name":"Radio","location":"s1","art":"` + art + `"}`
	if rec := do(t, handler, "POST", "/api/favorites", body); rec.Code != 204 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}

	file := fullBackup(t, do(t, handler, "GET", "/api/backup", "").Body.String())
	// And the largest codec script a restore takes, as an ST20 exports its own.
	script := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'#'}, web.CodecMaxBytes))
	file = strings.Replace(file, `"note":"`, `"codecScript":{"name":"st20_normal.cfg","data":"`+script+`"},"note":"`, 1)

	if len(file) <= web.MaxRequestBody || len(file) > web.BackupMaxBytes {
		t.Fatalf("export is %d bytes; want above %d and at most %d", len(file), web.MaxRequestBody, web.BackupMaxBytes)
	}

	if rec := do(t, handler, "POST", web.RestorePath, file); rec.Code >= 300 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var got []favorites.Entry

	err := json.Unmarshal(do(t, handler, "GET", "/api/favorites", "").Body.Bytes(), &got)
	if err != nil || len(got) != favorites.MaxStored {
		t.Fatalf("favorites after restore: %d entries, err %v", len(got), err)
	}

	if again := do(t, handler, "GET", "/api/backup", "").Body.String(); len(again) > web.BackupMaxBytes {
		t.Fatalf("export of the restored list is %d bytes, above %d", len(again), web.BackupMaxBytes)
	}
	// Larger than any valid export stays refused, and changes nothing.
	huge := strings.Replace(file, `"note":"`, `"note":"`+strings.Repeat("x", web.BackupMaxBytes), 1)
	if rec := do(t, handler, "POST", web.RestorePath, huge); rec.Code < 400 {
		t.Fatalf("oversized restore: %d, want a refusal", rec.Code)
	}
}

func TestFavoriteMustBePlayable(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	for _, body := range []string{
		`{"source":"AIRPLAY","name":"x","location":"s1"}`,
		`{"source":"TUNEIN","name":"x","location":"not an id"}`,
		`{"source":"SPOTIFY","name":"x","location":"s1"}`,
		`{"source":"TUNEIN","name":" ","location":"s1"}`,
		`{"source":"TUNEIN","name":"x","location":"http://"}`,
		`{"source":"TUNEIN","name":"x","location":"https:///x"}`,
	} {
		if rec := do(t, handler, "POST", "/api/favorites", body); rec.Code != 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}

// noZeroField fails for every field of v, at any depth, that still has its zero value.
func noZeroField(t *testing.T, path string, value reflect.Value) {
	t.Helper()

	switch value.Kind() { //nolint:exhaustive // the default checks every other kind as a whole
	case reflect.Struct:
		for i := range value.NumField() {
			noZeroField(t, path+"."+value.Type().Field(i).Name, value.Field(i))
		}
	case reflect.Slice:
		if value.Len() == 0 {
			t.Errorf("%s is empty: give it a value so the round trip proves it", path)
		}

		if value.Type() == reflect.TypeFor[[]settings.WakeAlarm]() {
			everyFieldOnce(t, path, value)

			return
		}

		for i := range value.Len() {
			noZeroField(t, path, value.Index(i))
		}
	default:
		if value.IsZero() {
			t.Errorf("%s is zero: give it a value so the round trip proves it", path)
		}
	}
}

// everyFieldOnce is noZeroField for a list whose items cannot each set every field, as an
// alarm plays a preset or an item: each field has a value in one of them.
func everyFieldOnce(t *testing.T, path string, list reflect.Value) {
	t.Helper()

	for field := range list.Type().Elem().NumField() {
		set := false
		for i := range list.Len() {
			set = set || !list.Index(i).Field(field).IsZero()
		}

		if !set {
			t.Errorf("%s.%s is zero everywhere: give it a value so the round trip proves it",
				path, list.Type().Elem().Field(field).Name)
		}
	}
}

// Every setting the speaker stores comes back from a backup on a fresh speaker, apart
// from the three the backup leaves out on purpose: the MQTT password, the schema version
// and the crashes already reported or dismissed. The fixture must set every
// field, so a setting added later is part of this test from the day it exists.
func TestRestoreRoundTripsEverySetting(t *testing.T) {
	t.Parallel()

	full := settings.Settings{
		SchemaVersion: 1,
		Name:          "Keuken",
		SourceNames:   []settings.SourceName{{Source: "AUX", Account: "AUX", Name: "Platenspeler"}},
		Language:      "nl",
		MQTT: settings.MQTT{
			Enabled: true, Host: "broker.example", Port: 8883, Username: "speaker", Password: "secret",
			BaseTopic: "soundtap/keuken", DiscoveryPrefix: "ha", TLS: true,
		},
		Audio:   settings.Audio{Volume: 23, Bass: -3, HasVolume: true, AutoOff: 45, MaxVolume: 80},
		Display: settings.Display{ClockOff: true, Hour12: true, Timezone: "Europe/Amsterdam"},
		Alarm:   settings.Alarm{Enabled: true, Time: "06:45", Slot: 3, Timezone: "Europe/Amsterdam"},
		Alarms: []settings.WakeAlarm{
			{
				ID: "a1", Enabled: true, Time: "06:45", Days: []int{1, 5}, Slot: 3, Volume: 16, FadeMinutes: 5,
				Name: "Werk", Timezone: "Europe/Amsterdam",
			},
			{
				ID: "b2", Enabled: true, Time: "09:00", Days: []int{}, Date: "2026-12-25",
				Item: &speaker.Item{Source: "TUNEIN", Name: "Radio 2", Location: "s12345", Art: ""},
			},
		},
		Multiroom:    settings.Multiroom{DissolveGroups: true, SyncVolume: true},
		Integrations: settings.Integrations{SpotifyOff: true, AirPlayOff: true},
		Channel:      "left",
		AuxName:      "Tape",
		CrashReports: settings.CrashReports{Enabled: true, Handled: []string{"panic-0123456789ab"}},
	}
	noZeroField(t, "Settings", reflect.ValueOf(full))

	stored := func(dir string) settings.Settings {
		t.Helper()

		var got settings.Settings

		raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
		if err != nil {
			t.Fatal(err)
		}

		err = json.Unmarshal(raw, &got)
		if err != nil {
			t.Fatal(err)
		}

		return got
	}

	from := t.TempDir()

	raw, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(from, "settings.json"), raw, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	old, _, _ := newServerAt(t, from)

	file := do(t, old.Handler(), "GET", "/api/backup", "").Body.String()
	if strings.Contains(file, full.MQTT.Password) {
		t.Fatal("the backup carries the MQTT password")
	}

	fresh, _, to := newServerSrv(t)
	if rec := do(t, fresh.Handler(), "POST", "/api/restore", file); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	got, want := stored(to), full
	want.MQTT.Password = ""
	want.CrashReports.Handled = nil // crashes belong to the speaker they happened on

	got.SchemaVersion = want.SchemaVersion
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after restore:\n got %+v\nwant %+v", got, want)
	}
}

// A backup restore keeps what was heard of a show its own preset starts, also when the other
// speakers told this one the show is no longer followed: the presets come back first.
func TestRestoreKeepsTheEpisodesOfAPresetShow(t *testing.T) {
	t.Parallel()

	const feed = "https://feeds.example.org/a.xml"

	handler, _ := newServer(t)
	heardMs := time.Now().Add(-time.Hour).UnixMilli()

	rec := do(t, handler, "PUT", "/api/presets/1",
		`{"source":"PODCAST","location":"resume:`+feed+`","name":"A"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("preset: %d %s", rec.Code, rec.Body)
	}

	var saved map[string]any

	decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &saved)
	saved["podcasts"] = map[string]any{
		"shows":    []any{},
		"progress": []any{map[string]any{"feed": feed, "id": "1", "positionMs": 5000, "updated": heardMs}},
	}

	file, _ := json.Marshal(saved) //nolint:errchkjson // maps of plain values

	do(t, handler, "DELETE", "/api/presets/1", "")

	gone := fmt.Sprintf(`{"shows":[{"feed":%q,"name":"A","gone":true,"updated":%d}],"progress":[]}`, feed, heardMs+1)
	do(t, handler, "POST", "/api/podcasts/merge", gone)

	if rec := do(t, handler, "POST", "/api/restore", string(file)); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var after map[string][]map[string]any

	decodeBody(t, do(t, handler, "GET", "/api/podcasts", ""), &after)

	if got := after["progress"]; len(got) != 1 || got[0]["id"] != "1" {
		t.Errorf("progress after the restore %+v, want episode 1", got)
	}
}

// A backup taken while an episode played that the speaker had not kept yet carries it on top
// of a full list of episodes: one more than a speaker keeps. Such a file restores; the oldest
// episode is the one left out.
func TestRestoreTakesAFullListOfEpisodesWithTheOneThatPlayed(t *testing.T) {
	t.Parallel()

	const feed = "https://feeds.example.org/a.xml"

	handler, _ := newServer(t)
	heardMs := time.Now().Add(-time.Hour).UnixMilli()

	var saved map[string]any

	decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &saved)

	progress := make([]any, 0, 201)
	for i := range 201 {
		progress = append(progress, map[string]any{
			"feed": feed, "id": fmt.Sprint("e", i), "done": true, "updated": heardMs - int64(i),
		})
	}

	saved["podcasts"] = map[string]any{"shows": []any{}, "progress": progress}
	file, _ := json.Marshal(saved) //nolint:errchkjson // maps of plain values

	if rec := do(t, handler, "POST", "/api/restore", string(file)); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var after map[string][]map[string]any

	decodeBody(t, do(t, handler, "GET", "/api/podcasts", ""), &after)

	got := after["progress"]
	if len(got) != 200 || got[0]["id"] != "e0" || got[199]["id"] != "e199" {
		t.Errorf("after the restore %d episodes, want e0 to e199", len(got))
	}
}

// A store that could not be read holds nothing in memory, though its file may be intact. An
// export of it would carry an empty list or the defaults, and restoring that file would wipe
// what the owner had: the export is refused instead.
func TestBackupRefusedOverAnUnreadableStore(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"favorites.json", "settings.json"} {
		dir := t.TempDir()

		// A directory: EISDIR, so the store is read-only.
		err := os.Mkdir(filepath.Join(dir, name), 0o700)
		if err != nil {
			t.Fatal(err)
		}

		srv, _, _ := newServerAt(t, dir)

		rec := do(t, srv.Handler(), "GET", "/api/backup", "")
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s unreadable: export = %d, want 500 rather than a file without it; body %.200s",
				name, rec.Code, rec.Body)
		}
	}

	// presets.json is soundtapd's: what opening it found reaches the server as PresetsLoadErr.
	srv, _, _ := newServerAt(t, t.TempDir())
	srv.ReconfigureForTest(func(o *web.Options) {
		o.Health.PresetsLoadErr = func() error { return fmt.Errorf("%w: EIO", atomicjson.ErrUnreadable) }
	})

	rec := do(t, srv.Handler(), "GET", "/api/backup", "")
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("presets.json unreadable: export = %d, want 500 rather than a file with no presets", rec.Code)
	}
}

// A speaker follows at most podcasts.MaxShows shows. A restore follows the backup's shows, and
// one more than the list takes is not followed: the result names it, so the owner knows.
func TestRestoreSaysWhichPodcastsItCouldNotFollow(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	var saved map[string]any

	decodeBody(t, do(t, handler, "GET", "/api/backup", ""), &saved)

	shows := make([]any, 0, podcasts.MaxShows+1)
	for i := range podcasts.MaxShows + 1 {
		shows = append(shows, map[string]any{
			"feed": fmt.Sprintf("https://feeds.example.org/%d.xml", i), "name": fmt.Sprintf("Show %d", i),
			"updated": time.Now().UnixMilli(),
		})
	}

	saved["podcasts"] = map[string]any{"shows": shows, "progress": []any{}}
	file, _ := json.Marshal(saved) //nolint:errchkjson // maps of plain values

	rec := do(t, handler, "POST", "/api/restore", string(file))
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	var result struct {
		NotFollowed []string `json:"podcastsNotFollowed"`
	}

	decodeBody(t, rec, &result)

	want := []string{fmt.Sprintf("Show %d", podcasts.MaxShows)}
	if !slices.Equal(result.NotFollowed, want) {
		t.Errorf("restore result names %q as not followed, want %q; body %s", result.NotFollowed, want, rec.Body)
	}
}

// A name of only zero-width characters shows as a blank speaker everywhere: the settings
// refuse it, and a backup taken while a speaker still had one restores without it,
// keeping the name the speaker has.
func TestAnInvisibleNameIsRefusedAndARestoreKeepsTheName(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()

	rec := do(t, handler, "PUT", "/api/settings", `{"name":"\u200b\u200b"}`)
	if rec.Code != 400 {
		t.Fatalf("PUT a zero-width name: %d %s, want 400", rec.Code, rec.Body)
	}

	do(t, handler, "PUT", "/api/settings", `{"name":"Keuken","auxName":"Platenspeler"}`)
	saved := do(t, handler, "GET", "/api/backup", "").Body.String()

	blank := strings.ReplaceAll(saved, `"name":"Keuken"`, `"name":"\u200b"`)

	blank = strings.Replace(blank, `"auxName":"Platenspeler"`, `"auxName":"\u200b"`, 1)
	if blank == saved {
		t.Fatal("backup carries no name")
	}

	if rec := do(t, handler, "POST", "/api/restore", blank); rec.Code != 200 {
		t.Fatalf("restore with a zero-width name: %d %s", rec.Code, rec.Body)
	}

	if got := do(t, handler, "GET", "/api/settings", "").Body.String(); !strings.Contains(got, `"name":"Keuken"`) ||
		!strings.Contains(got, `"auxName":"Platenspeler"`) {
		t.Fatalf("after restore: %s", got)
	}
}

// A backup taken while the API still took "Local" as a zone restores without it: the
// speaker keeps its own clock, and an alarm without a zone rings at the same time as before.
func TestRestoreLeavesOutALocalZone(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()

	zones := `{"display":{"timezone":"Europe/Amsterdam"},"alarm":{"time":"07:00","timezone":"Europe/Amsterdam"}}`
	do(t, handler, "PUT", "/api/settings", zones)
	saved := do(t, handler, "GET", "/api/backup", "").Body.String()

	local := strings.ReplaceAll(saved, `"timezone":"Europe/Amsterdam"`, `"timezone":"Local"`)
	if local == saved {
		t.Fatal("backup carries no zone")
	}

	if rec := do(t, handler, "POST", "/api/restore", local); rec.Code != 200 {
		t.Fatalf("restore with a Local zone: %d %s", rec.Code, rec.Body)
	}

	got := do(t, handler, "GET", "/api/settings", "").Body.String()
	if strings.Contains(got, `"Local"`) || !strings.Contains(got, `"timezone":"Europe/Amsterdam"`) {
		t.Fatalf("after restore: %s", got)
	}
}
