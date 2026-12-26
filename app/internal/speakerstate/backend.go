// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/wifi"
)

// SetType renames the product after the server started, for a model whose name is only known
// once it runs: the SoundTouch adapter takes its host product's.
func (s *Speaker) SetType(t string) {
	s.lock()
	s.Type = t
	s.unlock()
}

func (s *Speaker) Info(ctx context.Context) (*speaker.Info, error) {
	err := live(ctx)
	if err != nil {
		return nil, err
	}

	s.lock()
	defer s.unlock()

	return &speaker.Info{
		DeviceID: s.DeviceID,
		Name:     s.Name,
		Type:     s.Type,
		Software: s.Software,
		IP:       s.IP,
	}, nil
}

func (s *Speaker) NowPlaying(ctx context.Context) (*speaker.NowPlaying, error) {
	err := live(ctx)
	if err != nil {
		return nil, err
	}

	s.lock()
	defer s.unlock()

	return s.nowPlayingLocked(), nil
}

// nowPlayingLocked is NowPlaying under a lock the caller holds.
func (s *Speaker) nowPlayingLocked() *speaker.NowPlaying {
	if s.source == sourceStandby {
		return &speaker.NowPlaying{
			Source: sourceStandby, PlayStatus: s.playStatus,
		}
	}

	station := s.station
	if s.source == sourceAUX && s.auxName != nil {
		if n := s.auxName(); n != "" {
			station = n
		}
	}

	failed := s.playStatus == stateStop && s.failedGen == s.playGen
	reason := ""

	if failed {
		reason = s.failReason
	}

	return &speaker.NowPlaying{
		Source:     s.source,
		Track:      s.track,
		Artist:     s.artist,
		Album:      s.album,
		Station:    station,
		StationID:  stationIDFromLocation(s.location),
		Location:   s.location,
		Art:        s.art,
		PlayStatus: s.playStatus,
		Failed:     failed,
		FailReason: reason,
		Unheard:    s.unheard,
		CanSkip:    s.source == sourceBT && s.phonePlayer,
		Podcast:    s.podcastRefLocked(),
	}
}

func (s *Speaker) Presets(ctx context.Context) ([]speaker.Preset, error) {
	err := live(ctx)
	if err != nil {
		return nil, err
	}

	s.lock()
	defer s.unlock()

	out := make([]speaker.Preset, 0, len(s.presets))
	for _, slot := range sortedSlots(s.presets) {
		preset := s.presets[slot]
		if preset.Location == "" {
			continue
		}

		out = append(out, speaker.Preset{
			Slot:      slot,
			Name:      preset.Name,
			StationID: preset.stationID(),
			Source:    preset.Source,
			Type:      preset.Type,
			Location:  preset.Location,
			Logo:      preset.Art,
		})
	}

	return out, nil
}

func (s *Speaker) Volume(ctx context.Context) (int, error) {
	err := live(ctx)
	if err != nil {
		return 0, err
	}

	s.lock()
	defer s.unlock()

	return s.volume, nil
}

// SetVolume sets the master volume as a percentage, clamped to 0 and the owner's maximum
// volume (ADR 0156), else 100. It lifts a mute only when the level goes up, as stock
// SetTargetVolume does: the same or a lower level on a muted speaker is stored for the
// unmute and stays silent.
//
// A change is pushed to listeners, because this is not only the web UI's own
// slider: AirPlay senders carry their own volume control, and the Home app,
// Control Center and the phone's hardware keys all drive it. A browser showing
// the speaker must follow that, not sit on a stale number until its next poll.
func (s *Speaker) SetVolume(ctx context.Context, level int) error {
	return s.writeVolume(ctx, level, raiseFromStored)
}

// SetHeardVolume is SetVolume for a controller that was shown the level heard, 0 while
// muted (the Home tile, Spotify): to it any level above 0 on a muted speaker is a raise,
// so it unmutes, even below the level stored for the unmute.
func (s *Speaker) SetHeardVolume(ctx context.Context, level int) error {
	return s.writeVolume(ctx, level, raiseFromHeard)
}

// SetUnmutedVolume sets a level that plays unmuted, whatever it is: one the soundbar's
// processor or the adapter's host reported unmuted, or the alarm's. The level and the
// end of the mute are one step, so a mute pressed meanwhile is not lost.
func (s *Speaker) SetUnmutedVolume(ctx context.Context, level int) error {
	return s.writeVolume(ctx, level, playUnmuted)
}

// SwapVolume sets level only if the stored level is still expect, and never ends a mute:
// on a muted speaker it changes the level an unmute returns to. It reports whether it set
// it. The sleep timer's fade uses it, so a level or a mute someone sets between its read
// and its write is not overwritten or lifted.
func (s *Speaker) SwapVolume(ctx context.Context, expect, level int) (bool, error) {
	_, ok, err := s.writeVolumeIf(ctx, keepMute, func(stored int) (int, bool) { return level, stored == expect })

	return ok, err
}

// unmuteRule is when a level written to a muted speaker ends the mute.
type unmuteRule int

const (
	raiseFromStored unmuteRule = iota // a level above the one stored for the unmute
	raiseFromHeard                    // a level above the one heard, 0 while muted
	playUnmuted                       // any level: it is played unmuted
	keepMute                          // never
)

func (s *Speaker) writeVolume(ctx context.Context, level int, rule unmuteRule) error {
	_, _, err := s.writeVolumeIf(ctx, rule, func(int) (int, bool) { return level, true })

	return err
}

// writeVolumeIf is writeVolume with the level decided under the lock from the stored one:
// decide returns the level, or false to leave the volume alone. It returns the level set.
func (s *Speaker) writeVolumeIf(
	ctx context.Context, rule unmuteRule, decide func(stored int) (int, bool),
) (int, bool, error) {
	err := live(ctx)
	if err != nil {
		return 0, false, err
	}

	s.lock()
	s.origin = speaker.OriginOf(ctx)

	level, ok := decide(s.volume)
	if !ok {
		s.unlock()

		return 0, false, nil
	}

	// Asked above the owner's maximum: the level stops there, and the volume hooks fire
	// even when it sat there already, so a processor, host or Spotify app that asked for
	// more is set back to it rather than left playing or showing the louder level.
	asked := level
	clipped := level > s.topLocked()
	level = clamp(level, 0, s.topLocked())
	before := s.outputLocked()

	// The level a raise is measured from; -1 makes any level end the mute.
	from := map[unmuteRule]int{
		raiseFromStored: s.volume, raiseFromHeard: before, playUnmuted: -1, keepMute: math.MaxInt,
	}[rule]

	// Turning it up is asking to hear it, also past the maximum: measured by what was asked.
	unmute := s.muted && asked > from

	changed := level != s.volume || unmute || clipped
	s.volume, s.muted = level, s.muted && !unmute
	notify := s.onPlayChange

	if clipped && !s.muted {
		before = -1 // no level is -1: the hooks fire
	}

	volChanged := s.volumeHookLocked(before)
	s.unlock()

	if volChanged != nil {
		volChanged()
	}

	if changed && notify != nil {
		notify()
	}

	return level, true, nil
}

func (s *Speaker) Bass(ctx context.Context) (*speaker.Bass, error) {
	err := live(ctx)
	if err != nil {
		return nil, err
	}

	s.lock()
	defer s.unlock()

	return &speaker.Bass{
		Actual:  s.bassActual,
		Target:  s.bassTarget,
		Min:     s.bassMin,
		Max:     s.bassMax,
		Default: s.bassDefault,
	}, nil
}

// NoBass gives the speaker stock's Wireless Link range, 0..0: no bass control.
func (s *Speaker) NoBass() {
	s.lock()
	s.bassMin, s.bassMax, s.bassTarget, s.bassActual = 0, 0, 0, 0
	s.unlock()
}

func (s *Speaker) SetBass(ctx context.Context, level int) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()
	lvl := clamp(level, s.bassMin, s.bassMax)
	s.bassTarget, s.bassActual = lvl, lvl
	s.unlock()

	return nil
}

const (
	networkWifi     = "wifi"
	networkEthernet = "ethernet"
)

// wiredAddr is eth0's IPv4 address while a cable is in, "" otherwise (no port, no cable or
// no lease yet), and always "" off the speaker. Only the ST20 and the ST300 have the port;
// the init script drops the address when the cable goes.
func (s *Speaker) wiredAddr() string {
	if s.wiredIP != nil {
		return s.wiredIP()
	}

	return WiredIP(Eth0())
}

// Eth0 is what the kernel says about eth0: whether it has carrier, and its addresses. Off
// the speaker, without the port or while eth0 is down it reports neither.
func Eth0() (bool, []net.Addr) {
	// Only on the speaker: a test or dev host has an eth0 of its own.
	if os.Getenv("SOUNDTAP_FIRMWARE") != "1" {
		return false, nil
	}
	// The carrier file is absent without eth0 and unreadable while eth0 is down.
	b, err := os.ReadFile("/sys/class/net/eth0/carrier")
	if err != nil || strings.TrimSpace(string(b)) != "1" {
		return false, nil
	}

	ifc, err := net.InterfaceByName("eth0")
	if err != nil {
		return true, nil
	}

	addrs, err := ifc.Addrs()
	if err != nil {
		return true, nil
	}

	return true, addrs
}

// WiredIP is the address the speaker runs its cable on, given eth0's state: its first IPv4
// address while it has carrier, "" without carrier or before the lease.
//
//nolint:revive // flag-parameter: carrier is eth0's state as Eth0 reads it, not a mode.
func WiredIP(carrier bool, addrs []net.Addr) string {
	if !carrier {
		return ""
	}

	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return n.IP.String()
		}
	}

	return ""
}

// Wired reports whether the speaker runs on its cable: eth0 has carrier and an address.
// It reads the live link; it has no test seam, unlike Speaker.wiredAddr.
func Wired() bool { return WiredIP(Eth0()) != "" }

// The setup network as the Wi-Fi manager starts it: its address, its fallback SSID and
// the 32-byte cap on an SSID.
const (
	SetupAPAddress    = wifi.APAddress
	setupSSIDFallback = wifi.APFallback
	maxSSIDBytes      = wifi.MaxSSIDBytes
)

// SetupSSID is the name of the speaker's setup network, the one the Wi-Fi manager gives
// the AP: the name soundtapd published, or the fixed fallback if there is none or it does
// not fit an SSID.
func SetupSSID() string {
	path := os.Getenv("SOUNDTAP_SETUP_NAME")
	if path == "" {
		path = "/run/soundtap/default-name"
	}

	b, err := os.ReadFile(path) //nolint:gosec // the path comes from the init script's environment

	name, _, _ := strings.Cut(string(b), "\n")
	if err != nil || name == "" || len(name) > maxSSIDBytes {
		return setupSSIDFallback
	}

	return name
}

func (s *Speaker) NetworkInfo(ctx context.Context) (*speaker.Network, error) {
	err := live(ctx)
	if err != nil {
		return nil, err
	}

	// A cable wins, as on stock: with eth0 up Wi-Fi settings no longer decide the route,
	// and the UI said "Wi-Fi" on an ST20 that was plugged in. It wins over the setup AP
	// too, which can run beside the cable (an ST20 with no Wi-Fi saved): the speaker is on
	// the LAN, not on its own setup network.
	if ip := s.wiredAddr(); ip != "" {
		return &speaker.Network{Type: networkEthernet, IP: ip}, nil
	}

	if marker := os.Getenv("SOUNDTAP_SETUP_AP_MARKER"); marker != "" {
		// The marker path is the init script's own setting, not input.
		_, statErr := os.Stat(marker) //nolint:gosec // see above.
		if statErr == nil {
			return &speaker.Network{
				Type: networkWifi, SSID: SetupSSID(), IP: SetupAPAddress,
			}, nil
		}
	}
	// Read the live association before taking the lock: liveWifiLink takes it itself,
	// and shelling out under s.mu would stall every other API call for the duration.
	link, live := s.liveWifiLink(ctx)

	s.lock()
	defer s.unlock()

	if strings.TrimSpace(s.IP) == "" {
		return nil, errNoInterface
	}

	if os.Getenv("SOUNDTAP_WIFI_MODE") == wifiModeBCO {
		if live {
			return &speaker.Network{
				Type: networkWifi, SSID: link.ssid, IP: s.IP,
			}, nil
		}

		return &speaker.Network{Type: networkEthernet, IP: s.IP}, nil
	}
	// What wpa_supplicant reports wins: s.wifiSSID is only what someone last asked us to
	// join, which says nothing about what we are on now (and is a placeholder until the
	// first join through the UI). Fall back to it only where there is no supplicant to ask.
	if live {
		return &speaker.Network{
			Type: networkWifi, SSID: link.ssid, Signal: link.signal, Dbm: link.dbm, LinkMbps: link.mbps, MHz: link.mhz,
			IP: s.IP,
		}, nil
	}

	return &speaker.Network{Type: networkWifi, SSID: s.wifiSSID, IP: s.IP}, nil
}

func (s *Speaker) SetName(ctx context.Context, name string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()
	s.Name = name
	s.unlock()

	return nil
}

func (s *Speaker) Key(ctx context.Context, key string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.pressKey(key, speaker.OriginOf(ctx), nil)

	return nil
}

// Resume is what ResumeIf starts again, as now playing named it.
type Resume struct {
	Slot                        int // the preset key that started it; 0 for none
	Source, Location, Name, Art string
	// Podcast is the episode when a podcast played, and Position how far it was.
	Podcast  speaker.Podcast
	Position time.Duration
}

// ResumeIf plays preset what.Slot as its key does, or with slot 0 selects the source at its
// location as Select does, only if approve approves the speaker's state: the check and the
// change share one hold of the lock, so a key, a selection or a volume change cannot come
// between them. A slot that no longer holds a station or UPnP location (the owner changed or
// moved that preset since it started) is not pressed: location is selected as with slot 0.
// A podcast goes on as one (resumePodcast). It says whether it played.
func (s *Speaker) ResumeIf(ctx context.Context, what *Resume, approve func(*StatusSnapshot) bool) (bool, error) {
	err := live(ctx)
	if err != nil {
		return false, err
	}

	if what.Podcast.Feed != "" {
		return s.resumePodcast(speaker.OriginOf(ctx), what, approve), nil
	}

	slot, source, location := what.Slot, what.Source, what.Location

	if slot > 0 {
		moved := false
		played := s.pressKey("PRESET_"+strconv.Itoa(slot), speaker.OriginOf(ctx), func(status *StatusSnapshot) bool {
			// pressKey holds the lock. Only a station or a UPnP item can be played by its
			// location; a Spotify preset is pressed, since the phone moves its location on.
			held := s.presets[slot]
			moved = (source == sourceTuneIn || source == sourceUPnP) &&
				(held.Source != source || held.Location != location)

			return !moved && approve(status)
		})

		if !moved {
			return played, nil
		}
	}

	s.lock()
	defer s.unlock()

	if status := s.statusLocked(); !approve(&status) {
		return false, nil
	}

	s.origin = speaker.OriginOf(ctx)
	s.applySourceLocked(source, location, what.Name, what.Art)

	return true, nil
}

func (s *Speaker) Select(ctx context.Context, source, itemType, location, name, account, art string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	_ = itemType
	_ = account

	s.lock()
	defer s.unlock()

	s.origin = speaker.OriginOf(ctx)
	s.applySourceLocked(source, location, name, art)

	return nil
}

// SelectAt selects location like Select, starting at offset into it: a UPnP file the
// controller seeks in or resumes.
func (s *Speaker) SelectAt(ctx context.Context, source, location, name, art string, offset time.Duration) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()
	defer s.unlock()

	s.origin = speaker.OriginOf(ctx)
	s.applySourceLocked(source, location, name, art)
	s.startAt = offset

	return nil
}

// SetSource makes an external source (AIRPLAY/BLUETOOTH/SPOTIFY) own the amp. STANDBY
// is not a source: it is a real standby, as leaving a multiroom group asks for. Taken as
// a source it reported PLAY_STATE and made STANDBY the wake target.
func (s *Speaker) SetSource(ctx context.Context, source string) error {
	if source == sourceStandby {
		return s.EnterStandby(ctx)
	}

	err := live(ctx)
	if err != nil {
		return err
	}

	s.lock()

	if s.source != source {
		s.origin = speaker.OriginOf(ctx)

		if source == sourceSpotify && s.spotifyItem.Source == sourceSpotify {
			p := s.spotifyItem
			s.applySourceLocked(source, p.Location, p.Name, p.Art)
		} else {
			s.applySourceLocked(source, "", source, "")
		}

		s.spotifyItem = Preset{}
	}

	s.unlock()

	return nil
}

// maxVolume is the top of the volume scale.
const maxVolume = 100

// The refusals the speaker's API reports, as clients show them.
var (
	errNoInterface     = errors.New("no active network interface")
	errNoNotifyURL     = errors.New("notification URL is required")
	errPresetSlot      = errors.New("preset slot out of range")
	errSSIDRequired    = errors.New("ssid required")
	errOpenPassword    = errors.New("open network must not have a password")
	errWPAPassword     = errors.New("WPA password must be 8..63 bytes without control characters")
	errUnknownSecurity = errors.New("unknown security")
	errWEPKey          = errors.New("WEP key must be 5 or 13 characters, or 10 or 26 hex digits")
	errWEPStockBCO     = errors.New("WEP is joined once SoundTap's network card app runs")
	errWifiDisabled    = errors.New("wifi setup is disabled on this speaker")
)

// live is nil while ctx is, and otherwise why the request ended.
func live(ctx context.Context) error {
	err := ctx.Err()
	if err != nil {
		return fmt.Errorf("speaker state: %w", err)
	}

	return nil
}
