// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/radiobrowser"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/store"
)

// The sizes and mode of what is read and written of stock's files.
const (
	stockXMLLimit      = 64 << 10 // stock's SystemConfigurationDB.xml and Presets.xml
	stockClockXMLLimit = 16 << 10 // stock's ClockDisplay.xml
	stockTakenMode     = 0o600
)

// readStockDeviceName reads the name from stock's SystemConfigurationDB.xml, cut to what a
// SoundTap name holds: "" with the reason when there is none (fs.ErrNotExist for no file), ""
// and nil for an empty name.
func readStockDeviceName(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open stock configuration: %w", err)
	}
	defer file.Close()

	var config struct {
		DeviceName string `xml:"DeviceName"`
	}

	err = xml.NewDecoder(io.LimitReader(file, stockXMLLimit)).Decode(&config)
	if err != nil {
		return "", fmt.Errorf("parse stock configuration: %w", err)
	}

	return settings.FitName(config.DeviceName), nil
}

// stockTakenName marks a home whose first start after an install from stock is behind it.
// A factory reset removes presets and settings and leaves this file as stockResetMarker, so
// the next start does not take the reset for that first start and bring stock's name and
// presets back.
const stockTakenName = ".stock-imported"

// stockResetMarker is the first line of the marker after a factory reset. Stock's files stay
// on the volume (ADR 0129), so while SoundTap stays installed the marker still keeps them out,
// at every start. The installer, which only ever runs under Bose's software, removes a marker
// that starts so (end_reset in installer.c): the first start after that install from stock
// takes stock's name, presets, Wi-Fi and clock over as on a speaker that never ran SoundTap.
// The lines after it are stockMarker's: a build from before this line existed (a rollback or
// a downgrade after the reset) skips the line, finds stock's presets as recorded and takes
// nothing over, where a bare "reset" would read to it as every slot changed.
const stockResetMarker = "reset\n"

// stockLeftovers reads what stock left behind for this start to take over: its name, its
// presets and its clock settings. Each is nil when there is nothing to take over. home is
// set when this start takes something over: the first start after an install from stock
// (all three), or a later one that takes over presets stock changed after a return to Bose
// (the presets only). finish then records that the takeover is behind it.
type stockLeftovers struct {
	name    func() string
	presets func() stockPresetSet
	clock   func() (settings.Display, bool)
	home    string
}

// stockTakeover is what this start takes over from stock: everything on the first start
// after an install from Bose's software; after that only the presets of slots stock changed
// (stockReturnTakeover), else nothing. Each part logs what stock's
// file gave, so a takeover that brings nothing says why.
func stockTakeover(home string, log *slog.Logger) stockLeftovers {
	if stockTaken(home) {
		return stockReturnTakeover(home, log)
	}

	layout := layoutFor(home)

	log.Info("first start after an install from stock: taking over its name, presets and clock")

	return stockLeftovers{
		name: func() string {
			name, err := readStockDeviceName(layout.stockConfigPath)
			logStockRead(log, "name", layout.stockConfigPath, err)

			return name
		},
		presets: func() stockPresetSet {
			presets, skipped, err := readStockPresets(layout.stockPresetsPath)
			logStockRead(log, "presets", layout.stockPresetsPath, err)

			for _, skip := range skipped {
				log.Info("stock preset not taken over", "slot", skip.slot, "source", skip.source, "why", skip.why)
			}

			for _, wait := range presets.pending {
				log.Info("stock preset waits for a Radio Browser lookup", "slot", wait.Slot, "name", wait.Name)
			}

			if err == nil {
				log.Info("stock presets read",
					"taken", len(presets.taken), "pending", len(presets.pending), "skipped", len(skipped))
			}

			return presets
		},
		clock: func() (settings.Display, bool) {
			display, ok := stockClock(layout.stockClockPath, layout.stockLocaltimePath)
			if !ok {
				log.Info("stock clock settings: none to take over", "path", layout.stockClockPath)
			}

			return display, ok
		},
		home: home,
	}
}

// finish records that the takeover is behind this home, after its name, presets and clock
// were stored: a start that stops before that takes them over again next time.
func (s stockLeftovers) finish(log *slog.Logger) {
	if s.home == "" {
		return
	}

	err := markStockTaken(s.home)
	if err != nil {
		log.Warn("record stock takeover", "err", err)

		return
	}

	log.Info("stock takeover recorded")
}

// logStockRead logs why reading one of stock's files gave nothing; a missing file is no
// fault (stock may never have written it), anything else is.
func logStockRead(log *slog.Logger, what, path string, err error) {
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		log.Info("stock "+what+": no file", "path", path)
	default:
		log.Warn("stock "+what+": not read", "path", path, "err", err)
	}
}

// stockTaken reports whether stock's name and presets were taken over already.
func stockTaken(home string) bool {
	_, err := os.Stat(filepath.Join(home, stockTakenName))

	return !errors.Is(err, fs.ErrNotExist)
}

// stockSums fingerprints what stock's Presets.xml (at path) holds that SoundTap takes over,
// by slot: the source, location and name of each preset, so a rewrite of the file, a date
// or a logo changes nothing. Empty when the file is missing, unreadable or holds none of
// those.
func stockSums(path string) map[int]string {
	set, _, err := readStockPresets(path)
	if err != nil {
		return nil
	}

	sums := map[int]string{}
	for _, preset := range set.taken {
		sums[preset.Slot] = fmt.Sprintf("%x",
			sha256.Sum256([]byte(preset.Source+"\n"+preset.Location+"\n"+preset.Name)))
	}

	for _, preset := range set.pending {
		sums[preset.Slot] = fmt.Sprintf("%x",
			sha256.Sum256([]byte(sourceRadioBrowser+"\n"+preset.UUID+"\n"+preset.Name)))
	}

	return sums
}

// stockMarker is the marker's content for home: a line "slot sum" for each of stockSums,
// "none" for no preset at all. Only a marker an earlier build wrote is empty.
func stockMarker(home string) string {
	sums := stockSums(layoutFor(home).stockPresetsPath)
	if len(sums) == 0 {
		return "none"
	}

	var out strings.Builder

	for _, slot := range slices.Sorted(maps.Keys(sums)) {
		fmt.Fprintf(&out, "%d %s\n", slot, sums[slot])
	}

	return out.String()
}

// stockReturnTakeover is the takeover of a start after the first: the presets of the slots
// where stock's now differ from what the marker recorded, which happens when the speaker
// went back to Bose's software and its owner changed presets there. Only those slots are
// replaced; the others, and the name and clock, stay as they are. Nothing when stock holds
// no preset to take over. A marker an earlier build wrote empty has nothing to compare
// with (and a file time written while the clock was wrong would lie): it only gets the
// current fingerprint.
func stockReturnTakeover(home string, log *slog.Logger) stockLeftovers {
	none := stockLeftovers{}

	data, err := os.ReadFile(filepath.Join(home, stockTakenName))
	if err != nil {
		return none
	}

	if strings.HasPrefix(string(data), stockResetMarker) {
		return none // nothing of stock's comes back until the next install from stock
	}

	if len(data) == 0 {
		err = markStockTaken(home)
		if err != nil {
			log.Warn("record stock's presets", "err", err)
		}

		return none
	}

	before := parseStockMarker(string(data))

	presetsPath := layoutFor(home).stockPresetsPath

	set, _, err := readStockPresets(presetsPath)
	if err != nil {
		return none
	}

	sums := stockSums(presetsPath)

	var changed []int

	for slot, sum := range sums {
		if before[slot] != sum {
			changed = append(changed, slot)
		}
	}

	if len(changed) == 0 {
		return none
	}

	slices.Sort(changed)
	log.Info("stock's presets changed since the takeover: taking those slots over", "slots", changed)

	return stockLeftovers{home: home, presets: func() stockPresetSet {
		return changedStockPresets(home, set, changed)
	}}
}

// changedStockPresets is what a return to stock replaces: stock's presets in the changed
// slots. A Radio Browser preset still waiting for its lookup in another slot stays waiting.
func changedStockPresets(home string, set stockPresetSet, changed []int) stockPresetSet {
	out := stockPresetSet{replace: changed}

	for _, preset := range set.taken {
		if slices.Contains(changed, preset.Slot) {
			out.taken = append(out.taken, preset)
		}
	}

	kept, _ := readPendingStockPresets(filepath.Join(home, stockPendingName))
	for _, preset := range kept.Presets {
		if !slices.Contains(changed, preset.Slot) {
			out.pending = append(out.pending, preset)
		}
	}

	for _, preset := range set.pending {
		if slices.Contains(changed, preset.Slot) {
			out.pending = append(out.pending, preset)
		}
	}

	return out
}

// parseStockMarker is the "slot sum" lines of a marker by slot.
func parseStockMarker(data string) map[int]string {
	before := map[int]string{}

	for line := range strings.SplitSeq(data, "\n") {
		slot, sum, ok := strings.Cut(line, " ")
		n, convErr := strconv.Atoi(slot)

		if ok && convErr == nil {
			before[n] = sum
		}
	}

	return before
}

// markStockTaken records the takeover with stock's preset fingerprint. Written whole and synced,
// as markStockReset is: a power cut soon after it must not leave one cut short, whose lost
// slots stockReturnTakeover would take as changed on stock and fill with stock's presets again.
func markStockTaken(home string) error {
	err := atomicjson.WriteFile(filepath.Join(home, stockTakenName), []byte(stockMarker(home)), stockTakenMode)
	if err != nil {
		return fmt.Errorf("mark stock taken over: %w", err)
	}

	return nil
}

// markStockReset leaves the marker as a factory reset does: see stockResetMarker. Written
// whole and synced: the reset does not reboot, and a power cut soon after it must not leave
// an empty marker (the reset forgotten) or none (stock taken over at the next start).
func markStockReset(home string) error {
	err := atomicjson.WriteFile(filepath.Join(home, stockTakenName), []byte(stockResetMarker+stockMarker(home)),
		stockTakenMode)
	if err != nil {
		return fmt.Errorf("mark stock reset: %w", err)
	}

	return nil
}

// stockPresetItem is what a preset in stock's Presets.xml plays.
type stockPresetItem struct {
	Source   string `xml:"source,attr"`
	Location string `xml:"location,attr"`
	Name     string `xml:"itemName"`
	Art      string `xml:"containerArt"`
}

// stockPreset is one preset in stock's Presets.xml.
type stockPreset struct {
	Slot int             `xml:"id,attr"`
	Item stockPresetItem `xml:"ContentItem"`
}

// stockPresetSet is what stock's Presets.xml gives: the TuneIn presets taken over as they
// are, and the Radio Browser presets that wait for their stream address to be looked up.
type stockPresetSet struct {
	taken   []store.Preset
	pending []pendingStockPreset
	// replace is set only after a return to stock: the slots to clear first, which stock's
	// presets here then fill. nil on the first start, which keeps the presets it finds.
	replace []int
}

// stockSkip is a preset in stock's file that is not taken over, and why.
type stockSkip struct {
	slot   int
	source string
	why    string
}

// readStockPresets reads stock's Presets.xml: the TuneIn presets to take over, the Radio
// Browser presets to look up, the others with the reason each is left out, and why the file
// gave nothing (fs.ErrNotExist for no file).
func readStockPresets(path string) (stockPresetSet, []stockSkip, error) {
	var none stockPresetSet

	file, err := os.Open(path)
	if err != nil {
		return none, nil, fmt.Errorf("open stock presets: %w", err)
	}
	defer file.Close()

	var doc struct {
		Presets []stockPreset `xml:"preset"`
	}

	err = xml.NewDecoder(io.LimitReader(file, stockXMLLimit)).Decode(&doc)
	if err != nil {
		return none, nil, fmt.Errorf("parse stock presets: %w", err)
	}

	var (
		out     stockPresetSet
		skipped []stockSkip
	)

	for _, preset := range doc.Presets {
		// Fitted, not refused: a name too long is cut and a logo too long dropped, as stock
		// held them.
		name, art := speaker.FitPreset(strings.TrimSpace(preset.Item.Art), preset.Item.Name)

		why := stockPresetProblem(preset.Slot, preset.Item, name, art)
		if why != "" {
			skipped = append(skipped, stockSkip{slot: preset.Slot, source: preset.Item.Source, why: why})

			continue
		}

		if preset.Item.Source == sourceRadioBrowser {
			out.pending = append(out.pending, pendingStockPreset{
				Slot: preset.Slot, UUID: stockRadioBrowserUUID(preset.Item.Location), Name: name, Logo: art,
			})

			continue
		}

		out.taken = append(out.taken, store.Preset{
			Slot: preset.Slot, StationID: stockStation(preset.Item.Location), Source: sourceTuneIn,
			Type: "stationurl", Location: preset.Item.Location, Name: name, Logo: art,
		})
	}

	return out, skipped, nil
}

// stockStation is the TuneIn station a stock preset's location names, "" for none.
func stockStation(location string) string {
	station, found := strings.CutPrefix(location, "/v1/playback/station/")
	if !found {
		return ""
	}

	return station
}

// stockRadioBrowserUUID is the Radio Browser station a stock preset's location names, ""
// for none.
func stockRadioBrowserUUID(location string) string {
	uuid, found := strings.CutPrefix(location, "/stations/byuuid/")
	if !found || !radiobrowser.ValidUUID(uuid) {
		return ""
	}

	return uuid
}

// stockPresetProblem is why a preset in stock's file is not taken over or looked up, ""
// when it is.
func stockPresetProblem(slot int, item stockPresetItem, name, art string) string {
	if slot < 1 || slot > speaker.PresetSlots {
		return "no preset slot " + strconv.Itoa(slot)
	}

	switch item.Source {
	case sourceTuneIn:
		if stockStation(item.Location) == "" {
			return "unknown TuneIn location " + item.Location
		}
	case sourceRadioBrowser:
		if stockRadioBrowserUUID(item.Location) == "" {
			return "unknown Radio Browser location " + item.Location
		}
	default:
		return "not a TuneIn or Radio Browser station"
	}

	err := speaker.CheckPreset(name, art)
	if err != nil {
		return err.Error()
	}

	return ""
}

// stockClock is the ST20 standby clock as stock left it (ClockDisplay.xml, every field an
// attribute of clockConfig; the zone also as the /mnt/nv/localtime link), in SoundTap's
// form; ok is false when stock left nothing to go by. Stock's clock is on by default and
// off with userEnable false or brightness 0; it does not dim otherwise, and neither does
// SoundTap's, so any other brightness changes nothing. A zone this build does not know is left out, and without a
// zone only an off clock is taken.
func stockClock(clockPath, localtimePath string) (settings.Display, bool) {
	var doc struct {
		Config stockClockConfig `xml:"clockConfig"`
	}

	var display settings.Display

	found := false

	file, err := os.Open(clockPath)
	if err == nil {
		found = xml.NewDecoder(io.LimitReader(file, stockClockXMLLimit)).Decode(&doc) == nil
		_ = file.Close()
	}

	config := doc.Config
	if found {
		display.ClockOff = config.Enable == "false" || strings.TrimSpace(config.Brightness) == "0"
		display.Hour12 = config.Format == "TIME_FORMAT_12HOUR_ID"
	}

	zone := strings.TrimSpace(config.Timezone)
	if zone == "" {
		target, linkErr := os.Readlink(localtimePath)
		if linkErr == nil {
			zone, _ = strings.CutPrefix(target, "/usr/share/zoneinfo/")
			if zone == target {
				zone = ""
			}
		}
	}

	if zone != "" && zone != "Local" { // Go's name for the system zone, which settings refuse
		_, zoneErr := time.LoadLocation(zone)
		if zoneErr == nil {
			display.Timezone = zone
		}
	}

	_, err = settings.NormalizeDisplay(display)
	if err != nil {
		return settings.Display{}, false
	}

	return display, found || display.Timezone != ""
}

// stockClockConfig is the clockConfig element of stock's ClockDisplay.xml.
type stockClockConfig struct {
	Timezone   string `xml:"timezoneInfo,attr"`
	Enable     string `xml:"userEnable,attr"`
	Format     string `xml:"timeFormat,attr"`
	Brightness string `xml:"brightnessLevel,attr"`
}

// takeStockClock gives the standby clock stock's settings on the first start after an
// install from Bose's software, so an ST20 shows its clock as before without the settings
// first being opened in a browser. Only on a speaker with a panel, and only while the
// clock has no settings of its own. fromStock reads stock's clock settings; it is nil when
// this is not that first start or the speaker has no panel.
func takeStockClock(set *settings.Store, fromStock func() (settings.Display, bool), log *slog.Logger) {
	if fromStock == nil || set.Get().Display != (settings.Display{}) {
		return
	}

	display, ok := fromStock()
	if !ok {
		return
	}

	err := set.SetDisplay(display)
	if err != nil {
		log.Warn("clock settings from stock not kept", "err", err)

		return
	}

	log.Info("clock settings taken over from stock",
		"off", display.ClockOff, "hour12", display.Hour12, "zone", display.Timezone)
}
