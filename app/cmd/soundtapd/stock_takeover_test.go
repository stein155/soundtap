// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/identity"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/store"
)

// stockDir makes the directory stock's files lie in for home and returns it.
func stockDir(t *testing.T, home string) string {
	t.Helper()

	dir := filepath.Dir(layoutFor(home).stockConfigPath)
	must(t, os.MkdirAll(dir, 0o755))

	return dir
}

func TestStockDeviceName(t *testing.T) {
	t.Parallel()

	stockConfigPath := filepath.Join(t.TempDir(), "SystemConfigurationDB.xml")
	stockDeviceName := func() string {
		name, _ := readStockDeviceName(stockConfigPath)

		return name
	}

	if got := stockDeviceName(); got != "" {
		t.Fatalf("no file gave %q", got)
	}

	xml := `<?xml version="1.0" encoding="UTF-8" ?>
<SystemConfiguration>
    <Password version="1">x</Password>
    <DeviceName> Woonkamer </DeviceName>
    <AccountAssociatedEMail />
</SystemConfiguration>`

	err := os.WriteFile(stockConfigPath, []byte(xml), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if got := stockDeviceName(); got != "Woonkamer" {
		t.Fatalf("stockDeviceName = %q, want Woonkamer", got)
	}

	err = os.WriteFile(stockConfigPath, []byte("<not xml"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if got := stockDeviceName(); got != "" {
		t.Fatalf("broken file gave %q", got)
	}
}

// A name longer than SoundTap holds (63 bytes, one DNS-SD label) is kept cut short, at a
// whole character: byte 63 falls inside the 2-byte "д". Refused whole, it left the speaker on
// its default name.
func TestStockDeviceNameTooLongIsCut(t *testing.T) {
	t.Parallel()

	stockConfigPath := filepath.Join(t.TempDir(), "SystemConfigurationDB.xml")
	long := "Колонка в спальне на втором этаже"

	config := "<SystemConfiguration><DeviceName>" + long + " дома</DeviceName></SystemConfiguration>"

	err := os.WriteFile(stockConfigPath, []byte(config), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	name, err := readStockDeviceName(stockConfigPath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = settings.NormalizeName(name)
	if err != nil || name != long {
		t.Fatalf("readStockDeviceName = %q (%v), want %q", name, err, long)
	}
}

// A stock name with control characters (or bidi controls, which also count against the 63
// bytes) is kept without them. Refused whole, it left the speaker on its default name.
func TestStockDeviceNameControlCharactersRemoved(t *testing.T) {
	t.Parallel()

	for doc, want := range map[string]string{
		"Woon&#x7F;kamer&#x85;&#9;":                   "Woonkamer",
		"Keuken&#10;boven":                            "Keukenboven",
		strings.Repeat("&#x202E;", 30) + "Slaapkamer": "Slaapkamer",
	} {
		stockConfigPath := filepath.Join(t.TempDir(), "SystemConfigurationDB.xml")
		config := "<SystemConfiguration><DeviceName>" + doc + "</DeviceName></SystemConfiguration>"

		err := os.WriteFile(stockConfigPath, []byte(config), 0o600)
		if err != nil {
			t.Fatal(err)
		}

		name, err := readStockDeviceName(stockConfigPath)
		if err != nil {
			t.Fatal(err)
		}

		_, err = settings.NormalizeName(name)
		if err != nil || name != want {
			t.Fatalf("readStockDeviceName(%s) = %q (%v), want %q", doc, name, err, want)
		}
	}
}

func TestStockPresets(t *testing.T) {
	t.Parallel()

	stockPresetsPath := filepath.Join(t.TempDir(), "Presets.xml")
	if got := stockPresets(stockPresetsPath); got.taken != nil || got.pending != nil {
		t.Fatalf("no file gave %+v", got)
	}

	const doc = `<?xml version="1.0" encoding="UTF-8" ?><presets>
	<preset id="1"><ContentItem source="TUNEIN" type="stationurl" location="/v1/playback/station/s17523">` +
		`<itemName>NPO Radio 1</itemName><containerArt></containerArt></ContentItem></preset>
	<preset id="2"><ContentItem source="SPOTIFY" type="tracklisturl" location="/playback/x">` +
		`<itemName>Mix</itemName></ContentItem></preset>
	<preset id="3"><ContentItem source="TUNEIN" type="stationurl" location="/v1/playback/station/s6712">` +
		`<itemName> </itemName></ContentItem></preset>
	<preset id="4"><ContentItem source="RADIO_BROWSER" type="stationurl" ` +
		`location="/stations/byuuid/005636e9-2142-497b-8f51-606d536fb18a" sourceAccount="" isPresetable="true" ` +
		`createdOn="1700000000" updatedOn="1700000000"><itemName>NPO Radio 2</itemName>` +
		`<containerArt>http://example.com/npo2.png</containerArt></ContentItem></preset>
	<preset id="5"><ContentItem source="RADIO_BROWSER" type="stationurl" location="/stations/byuuid/../x">` +
		`<itemName>Odd</itemName></ContentItem></preset>
	<preset id="6"><ContentItem source="TUNEIN" type="stationurl" location="/v1/playback/station/s182221">` +
		`<itemName>Radio Starfighter</itemName></ContentItem></preset>
	</presets>`

	err := os.WriteFile(stockPresetsPath, []byte(doc), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	set := stockPresets(stockPresetsPath)

	got := set.taken
	if len(got) != 2 || got[0].Slot != 1 || got[0].StationID != "s17523" || got[0].Name != "NPO Radio 1" ||
		got[1].Slot != 6 || got[1].StationID != "s182221" {
		t.Fatalf("presets = %+v", got)
	}
	// A Radio Browser preset waits for its stream address; one with a location that names
	// no station is left out.
	want := []pendingStockPreset{{
		Slot: 4, UUID: "005636e9-2142-497b-8f51-606d536fb18a", Name: "NPO Radio 2",
		Logo: "http://example.com/npo2.png", FirstSeen: time.Time{},
	}}
	if !reflect.DeepEqual(set.pending, want) {
		t.Fatalf("pending = %+v, want %+v", set.pending, want)
	}
}

// A stock preset whose name or logo SoundTap does not hold is kept fitted: the name cut at a
// whole character, the logo dropped. Refused whole, the preset was lost.
func TestStockPresetsTooLongAreFitted(t *testing.T) {
	t.Parallel()

	stockPresetsPath := filepath.Join(t.TempDir(), "Presets.xml")
	longName := strings.Repeat("Радио ", 11) // 66 characters
	longLogo := "http://example.com/" + strings.Repeat("a", 2048)
	doc := `<presets><preset id="1"><ContentItem source="TUNEIN" type="stationurl" ` +
		`location="/v1/playback/station/s17523"><itemName>` + longName + `</itemName>` +
		`<containerArt>` + longLogo + `</containerArt></ContentItem></preset>` +
		`<preset id="2"><ContentItem source="RADIO_BROWSER" type="stationurl" ` +
		`location="/stations/byuuid/005636e9-2142-497b-8f51-606d536fb18a"><itemName>NPO Radio 2</itemName>` +
		`<containerArt>` + longLogo + `</containerArt></ContentItem></preset></presets>`

	err := os.WriteFile(stockPresetsPath, []byte(doc), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	set := stockPresets(stockPresetsPath)

	wantName := strings.TrimSpace(string([]rune(longName)[:64]))
	if len(set.taken) != 1 || set.taken[0].Name != wantName || set.taken[0].Logo != "" {
		t.Fatalf("taken = %+v, want one named %q without a logo", set.taken, wantName)
	}

	if len(set.pending) != 1 || set.pending[0].Name != "NPO Radio 2" || set.pending[0].Logo != "" {
		t.Fatalf("pending = %+v, want NPO Radio 2 without a logo", set.pending)
	}
}

// stockClockFiles is the layout of a home on a temporary /mnt/nv with the stock clock files
// written as given: the ClockDisplay.xml text ("" for none) and the localtime link target
// ("" for none).
func stockClockFiles(t *testing.T, doc, link string) homeLayout {
	t.Helper()

	home := filepath.Join(t.TempDir(), "soundtap")
	layout := layoutFor(home)
	stockDir(t, home)

	if doc != "" {
		err := os.WriteFile(layout.stockClockPath, []byte(doc), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	if link != "" {
		err := os.Symlink(link, layout.stockLocaltimePath)
		if err != nil {
			t.Fatal(err)
		}
	}

	return layout
}

// clockXML is stock's ClockDisplay.xml as it stands on an ST20: every field an attribute.
func clockXML(attrs string) string {
	return `<?xml version="1.0" encoding="UTF-8" ?>
<clockDisplay>
    <clockConfig ` + attrs + ` />
</clockDisplay>`
}

func TestStockClock(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, doc, link string
		want            settings.Display
		ok              bool
	}{
		{"nothing left", "", "", settings.Display{ClockOff: false, Hour12: false, Timezone: ""}, false},
		{
			"off, 24 hours",
			clockXML(`timezoneInfo="Europe/Amsterdam" userEnable="false" timeFormat="TIME_FORMAT_24HOUR_ID" ` +
				`userOffsetMinute="0" brightnessLevel="70" userUtcTime="0"`),
			"/usr/share/zoneinfo/Europe/Amsterdam",
			settings.Display{ClockOff: true, Hour12: false, Timezone: "Europe/Amsterdam"},
			true,
		},
		{
			"on, 12 hours, stock's brightness to the default",
			clockXML(`timezoneInfo="America/New_York" userEnable="true" timeFormat="TIME_FORMAT_12HOUR_ID" ` +
				`brightnessLevel="40"`), "",
			settings.Display{ClockOff: false, Hour12: true, Timezone: "America/New_York"},
			true,
		},
		{
			"brightness 0 is off",
			clockXML(`timezoneInfo="Europe/Berlin" userEnable="true" timeFormat="TIME_FORMAT_24HOUR_ID" ` +
				`brightnessLevel="0"`), "",
			settings.Display{ClockOff: true, Hour12: false, Timezone: "Europe/Berlin"},
			true,
		},
		{
			"zone from the link alone", clockXML(`userEnable="true" timeFormat="TIME_FORMAT_24HOUR_ID"`),
			"/usr/share/zoneinfo/Europe/Amsterdam",
			settings.Display{ClockOff: false, Hour12: false, Timezone: "Europe/Amsterdam"},
			true,
		},
		{
			"no file, only the link", "", "/usr/share/zoneinfo/Europe/London",
			settings.Display{ClockOff: false, Hour12: false, Timezone: "Europe/London"},
			true,
		},
		{
			"an unknown zone is left out, so an on clock is not taken",
			clockXML(`timezoneInfo="Mars/Olympus" userEnable="true"`), "",
			settings.Display{ClockOff: false, Hour12: false, Timezone: ""},
			false,
		},
		{
			"Local is no zone, and the rest is still taken",
			clockXML(`timezoneInfo="Local" userEnable="false"`), "",
			settings.Display{ClockOff: true, Hour12: false, Timezone: ""},
			true,
		},
		{
			"a link outside zoneinfo is no zone", clockXML(`userEnable="false"`), "/etc/passwd",
			settings.Display{ClockOff: true, Hour12: false, Timezone: ""},
			true,
		},
		{
			"a broken file still gives the link's zone", "<clockDisplay", "/usr/share/zoneinfo/Europe/Paris",
			settings.Display{ClockOff: false, Hour12: false, Timezone: "Europe/Paris"},
			true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			layout := stockClockFiles(t, test.doc, test.link)
			got, ok := stockClock(layout.stockClockPath, layout.stockLocaltimePath)

			if got != test.want || ok != test.ok {
				t.Errorf("stockClock() = %+v, %v; want %+v, %v", got, ok, test.want, test.ok)
			}
		})
	}
}

// The clock is taken from stock only on the first start after an install, only with a
// panel, and never over settings the clock already has.
func TestTakeStockClock(t *testing.T) {
	t.Parallel()

	layout := stockClockFiles(t, clockXML(`timezoneInfo="Europe/Amsterdam" userEnable="false" `+
		`timeFormat="TIME_FORMAT_24HOUR_ID" brightnessLevel="70"`), "")
	fromStock := func() (settings.Display, bool) { return stockClock(layout.stockClockPath, layout.stockLocaltimePath) }

	want := settings.Display{ClockOff: true, Hour12: false, Timezone: "Europe/Amsterdam"}
	open := func() *settings.Store { return settings.Open(filepath.Join(t.TempDir(), "s.json")) }

	set := open()
	takeStockClock(set, fromStock, quietLog())

	if got := set.Get().Display; got != want {
		t.Errorf("first start with a panel: display = %+v, want %+v", got, want)
	}

	for name, run := range map[string]func(*settings.Store){
		"not from stock or no panel": func(s *settings.Store) { takeStockClock(s, nil, quietLog()) },
	} {
		s := open()
		run(s)

		if got := s.Get().Display; got != (settings.Display{ClockOff: false, Hour12: false, Timezone: ""}) {
			t.Errorf("%s: display = %+v, want untouched", name, got)
		}
	}

	own := open()

	mine := settings.Display{ClockOff: false, Hour12: true, Timezone: "Asia/Tokyo"}

	err := own.SetDisplay(mine)
	if err != nil {
		t.Fatal(err)
	}

	takeStockClock(own, fromStock, quietLog())

	if got := own.Get().Display; got != mine {
		t.Errorf("own settings replaced by stock's: %+v", got)
	}
}

// Stock's name and presets are taken over on the first start after an install, once: a
// factory reset followed by a restart must not bring them back.
func TestStockTakenOverOnceNotAfterReset(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// Not dir/soundtap: a reset of a speaker's own home clears its Bluetooth pairings too.
	home := filepath.Join(dir, "home")
	stock := stockDir(t, home)
	stockConfigPath := filepath.Join(stock, "SystemConfigurationDB.xml")
	stockPresetsPath := filepath.Join(stock, "Presets.xml")

	config := "<SystemConfiguration><DeviceName>Woonkamer</DeviceName></SystemConfiguration>"

	err := os.WriteFile(stockConfigPath, []byte(config), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	const doc = `<presets><preset id="1"><ContentItem source="TUNEIN" type="stationurl" ` +
		`location="/v1/playback/station/s17523"><itemName>NPO Radio 1</itemName></ContentItem></preset></presets>`

	err = os.WriteFile(stockPresetsPath, []byte(doc), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Mkdir(home, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	names := homeNames(dir)
	log := slog.New(slog.DiscardHandler)

	start := func() (string, int) {
		leftovers := stockTakeover(home, log)
		set := settings.Open(filepath.Join(home, "presets.json.settings"))
		name := identity.InitialName(set, &board, names, "", "SoundTap ST10", leftovers.name, log)
		stored := loadPresets(context.Background(), speakerstate.New(), filepath.Join(home, "presets.json"),
			leftovers.presets, log)
		leftovers.finish(log)

		n := len(stored.All())
		_ = set.Close()
		_ = stored.Close()

		return name, n
	}
	if name, n := start(); name != "Woonkamer" || n != 1 {
		t.Fatalf("first start: name %q, %d presets; want Woonkamer and 1", name, n)
	}

	// Stock's Radio Browser presets still waiting for their lookup go with the reset too.
	pendingPath := filepath.Join(home, stockPendingName)
	recordPendingStockPresets(pendingPath, []pendingStockPreset{{
		Slot: 2, UUID: "005636e9-2142-497b-8f51-606d536fb18a", Name: "NPO Radio 2", Logo: "", FirstSeen: time.Time{},
	}}, time.Now(), log)
	factoryReset(t.Context(), home, filepath.Join(dir, "wifi.conf"), nil, log, func() {})

	// The installer removes the marker a reset left by its first line (end_reset in
	// installer.c). The rest records stock's presets as a takeover does: a build from before
	// the reset line (a rollback after the reset) then finds no slot changed and takes none.
	marker := filepath.Join(home, stockTakenName)

	data, err := os.ReadFile(marker)
	if err != nil || !strings.HasPrefix(string(data), stockResetMarker) {
		t.Fatalf("marker after a reset = %q, %v; want it to start with %q", data, err, stockResetMarker)
	}

	sums := stockSums(stockPresetsPath)
	if recorded := parseStockMarker(string(data)); !maps.Equal(recorded, sums) || len(recorded) != 1 {
		t.Fatalf("marker after a reset records %v, want stock's presets %v", recorded, sums)
	}

	_, err = os.Stat(pendingPath)
	if !os.IsNotExist(err) {
		t.Fatalf("the pending stock presets survive a factory reset: %v", err)
	}

	if name, n := start(); name != "SoundTap ST10" || n != 0 {
		t.Fatalf("start after reset: name %q, %d presets; want SoundTap ST10 and none", name, n)
	}

	// While SoundTap stays installed nothing of stock's comes back, at any later start and
	// whatever stock's file holds: the reset left nothing to compare stock's presets with.
	must(t, os.WriteFile(stockPresetsPath, []byte(stockXML("1", "2")), 0o600))

	if name, n := start(); name != "SoundTap ST10" || n != 0 {
		t.Fatalf("second start after reset: name %q, %d presets; want SoundTap ST10 and none", name, n)
	}

	// Those starts left the marker as the reset wrote it. The installer, under Bose's
	// software, removes it: the start after that install is a first start again, and the
	// default name the starts after the reset stored gives way to stock's.
	after, err := os.ReadFile(marker)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatalf("marker after the starts that followed the reset = %q, %v; want %q", after, err, data)
	}

	must(t, os.Remove(marker))

	if name, n := start(); name != "Woonkamer" || n != 2 {
		t.Fatalf("install from stock after a reset: name %q, %d presets; want Woonkamer and 2", name, n)
	}
}

// A start that stops after reading stock's leftovers but before storing them (a crash, the
// watchdog, a reboot) takes them over again on the next start: the takeover is recorded
// only once its name, presets and clock are stored.
func TestStockTakeoverRecordedOnlyWhenFinished(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "soundtap")
	must(t, os.Mkdir(home, 0o755))
	must(t, os.WriteFile(filepath.Join(stockDir(t, home), "SystemConfigurationDB.xml"),
		[]byte("<SystemConfiguration><DeviceName>Woonkamer</DeviceName></SystemConfiguration>"), 0o600))

	log := slog.New(slog.DiscardHandler)

	first := stockTakeover(home, log)
	if first.name == nil || first.name() != "Woonkamer" {
		t.Fatal("the first start does not take stock's name over")
	}

	if stockTaken(home) {
		t.Fatal("the takeover is recorded before it was stored")
	}

	again := stockTakeover(home, log) // the first start stopped before finish
	if again.name == nil {
		t.Fatal("a start after one that stopped half-way does not take stock over again")
	}

	again.finish(log)

	if !stockTaken(home) {
		t.Fatal("finish did not record the takeover")
	}

	if after := stockTakeover(home, log); after.name != nil || after.presets != nil || after.clock != nil {
		t.Fatal("a start after a finished takeover takes stock over again")
	}

	stockTakeover(home, log).finish(log) // nothing to record: no error, still recorded

	if !stockTaken(home) {
		t.Fatal("the record went away")
	}
}

// The takeover logs what each of stock's files gave, so a first start that brings nothing
// over says why: a missing file, a file that does not parse, a preset left out.
func TestStockTakeoverLogsWhy(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "soundtap")
	must(t, os.Mkdir(home, 0o755))
	stock := stockDir(t, home)
	stockConfigPath := filepath.Join(stock, "SystemConfigurationDB.xml")
	stockPresetsPath := filepath.Join(stock, "Presets.xml")

	must(t, os.WriteFile(stockConfigPath, []byte("<SystemConfiguration><DeviceName>"), 0o600))
	must(t, os.WriteFile(stockPresetsPath, []byte(`<presets>`+
		`<preset id="1"><ContentItem source="TUNEIN" location="/v1/playback/station/s17523">`+
		`<itemName>NPO Radio 1</itemName></ContentItem></preset>`+
		`<preset id="2"><ContentItem source="SPOTIFY" location="/playback/x">`+
		`<itemName>Mix</itemName></ContentItem></preset>`+
		`<preset id="3"><ContentItem source="TUNEIN" location="/v1/other/s1">`+
		`<itemName>Odd</itemName></ContentItem></preset>`+
		`<preset id="4"><ContentItem source="RADIO_BROWSER" location="/stations/byuuid/`+
		`005636e9-2142-497b-8f51-606d536fb18a"><itemName>NPO Radio 2</itemName></ContentItem></preset>`+
		`</presets>`), 0o600))

	var buf bytes.Buffer

	log := slog.New(slog.NewTextHandler(&buf, nil))
	leftovers := stockTakeover(home, log)

	if got := leftovers.name(); got != "" {
		t.Fatalf("a broken configuration gave the name %q", got)
	}

	if got := leftovers.presets(); len(got.taken) != 1 || got.taken[0].Slot != 1 || len(got.pending) != 1 {
		t.Fatalf("presets = %+v", got)
	}

	_, ok := leftovers.clock()
	if ok {
		t.Fatal("no clock file gave clock settings")
	}

	out := buf.String()
	for _, want := range []string{
		`level=WARN msg="stock name: not read"`,
		`msg="stock preset not taken over" slot=2 source=SPOTIFY why="not a TuneIn or Radio Browser station"`,
		`msg="stock preset not taken over" slot=3 source=TUNEIN why="unknown TuneIn location /v1/other/s1"`,
		`msg="stock preset waits for a Radio Browser lookup" slot=4 name="NPO Radio 2"`,
		`msg="stock presets read" taken=1 pending=1 skipped=2`,
		`msg="stock clock settings: none to take over"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %s:\n%s", want, out)
		}
	}

	must(t, os.Remove(stockPresetsPath))
	buf.Reset()
	stockTakeover(home, log).presets()

	if !strings.Contains(buf.String(), `level=INFO msg="stock presets: no file"`) {
		t.Errorf("a missing Presets.xml is not logged as such:\n%s", buf.String())
	}
}

// stockXML is a stock Presets.xml with one TuneIn preset per slot id given.
func stockXML(ids ...string) string {
	var out strings.Builder

	out.WriteString("<presets>")

	for _, id := range ids {
		out.WriteString(`<preset id="` + id + `" createdOn="1" updatedOn="2"><ContentItem source="TUNEIN" ` +
			`type="stationurl" location="/v1/playback/station/s` + id + `"><itemName>Station ` + id +
			`</itemName></ContentItem></preset>`)
	}

	return out.String() + "</presets>"
}

// A speaker that went back to Bose's software and came back keeps SoundTap's home on the
// volume. The next start takes over the slots whose presets stock changed meanwhile, and
// nothing else: not the other slots, not what stock only rewrote, not a file it cannot read.
func TestStockTakeoverAfterReturnToStock(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "soundtap")
	must(t, os.Mkdir(home, 0o755))
	stockPresetsPath := filepath.Join(stockDir(t, home), "Presets.xml")
	write := func(doc string) { must(t, os.WriteFile(stockPresetsPath, []byte(doc), 0o600)) }
	log := slog.New(slog.DiscardHandler)
	marker := filepath.Join(home, stockTakenName)
	presetsFile := filepath.Join(home, "presets.json")

	write(stockXML("1", "2"))
	must(t, markStockTaken(home))
	must(t, os.WriteFile(presetsFile, []byte("[]"), 0o600))

	untouched := func(why string) {
		t.Helper()

		got := stockTakeover(home, log)
		if got.presets != nil || got.name != nil || got.clock != nil {
			t.Fatalf("%s: stock is taken over", why)
		}

		_, err := os.Stat(presetsFile)
		if err != nil {
			t.Fatalf("%s: presets.json is gone: %v", why, err)
		}
	}

	untouched("presets unchanged")
	write(strings.Replace(stockXML("1", "2"), `updatedOn="2"`, `updatedOn="9"`, 1))
	untouched("only a date rewritten")

	const spotifyOnly = `<presets><preset id="1"><ContentItem source="SPOTIFY" location="x"/></preset></presets>`

	for why, doc := range map[string]string{
		"file with no preset": "<presets/>",
		"file not parsing":    "<presets><preset",
		"only skipped":        spotifyOnly,
	} {
		write(doc)
		untouched(why)
	}

	must(t, os.Remove(stockPresetsPath))
	untouched("no file")

	write(stockXML("1", "3")) // slot 2 gone, slot 3 new, slot 1 as it was

	got := stockTakeover(home, log)

	if got.presets == nil || got.name != nil || got.clock != nil || got.home != home {
		t.Fatal("presets stock changed are not taken over, or more than presets")
	}

	set := got.presets()
	if !slices.Equal(set.replace, []int{3}) || len(set.taken) != 1 || set.taken[0].Slot != 3 {
		t.Fatalf("takeover = %+v, want slot 3 only", set)
	}

	got.finish(log)
	untouched("takeover recorded")

	// A marker an earlier build wrote empty has nothing to compare with: it gets the
	// fingerprint and the presets stay.
	must(t, os.WriteFile(marker, nil, 0o600))
	untouched("legacy marker")

	data, err := os.ReadFile(marker)
	if err != nil || len(data) == 0 {
		t.Fatalf("the legacy marker got no fingerprint: %q, %v", data, err)
	}

	untouched("legacy marker, second start")
}

// The slots stock changed replace what SoundTap held there; the others keep their presets.
func TestReturnToStockReplacesOnlyChangedSlots(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "soundtap")
	must(t, os.Mkdir(home, 0o755))
	stockPresetsPath := filepath.Join(stockDir(t, home), "Presets.xml")
	log := slog.New(slog.DiscardHandler)

	doc := stockXML("1", "2")
	must(t, os.WriteFile(stockPresetsPath, []byte(doc), 0o600))
	must(t, markStockTaken(home))

	path := filepath.Join(home, "presets.json")
	must(t, os.WriteFile(path, []byte(`[{"slot":1,"stationId":"s7","name":"Mine 1"},`+
		`{"slot":2,"stationId":"s8","name":"Mine 2"},{"slot":3,"stationId":"s6","name":"Mine 3"}]`), 0o600))

	// Slot 2 changed on stock, slot 1 did not, slot 3 stock has none.
	must(t, os.WriteFile(stockPresetsPath, []byte(strings.Replace(doc, "/s2\"", "/s9\"", 1)), 0o600))

	got := stockTakeover(home, log)
	if got.presets == nil {
		t.Fatal("slot 2 changed on stock, nothing is taken over")
	}

	loadPresets(context.Background(), speakerstate.New(), path, got.presets, log)

	opened, err := store.Open(path)
	must(t, err)

	names := map[int]string{}
	for _, preset := range opened.All() {
		names[preset.Slot] = preset.StationID
	}

	if want := map[int]string{1: "s7", 2: "s9", 3: "s6"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("presets after the takeover = %v, want %v", names, want)
	}
}

// stockPresets is readStockPresets without the skipped presets and the reason.
func stockPresets(path string) stockPresetSet {
	presets, _, _ := readStockPresets(path)

	return presets
}

// The marker is replaced whole, never rewritten in place: a power cut in the middle of the
// write leaves the old marker or the new one, not an empty or short one (atomicjson.WriteFile).
func TestStockMarkerIsReplacedWhole(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	must(t, markStockTaken(home))

	marker := filepath.Join(home, stockTakenName)

	before, err := os.Stat(marker)
	must(t, err)
	must(t, markStockTaken(home))

	after, err := os.Stat(marker)
	must(t, err)

	if os.SameFile(before, after) {
		t.Fatal("the marker was rewritten in place")
	}

	if after.Mode().Perm() != stockTakenMode {
		t.Fatalf("mode = %v", after.Mode().Perm())
	}
}
