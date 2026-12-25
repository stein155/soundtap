// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func TestPersistWifiProfileIsInertAndAtomic(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "wifi.conf")
	// A fixed ".tmp" name next to the target is predictable: a symlink planted there
	// must not redirect the PSK into another file: one atomic writer.
	victim := filepath.Join(dir, "victim")

	err := os.WriteFile(victim, []byte("keep"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink(victim, path+".tmp")
	if err != nil {
		t.Fatal(err)
	}

	ssid := `$(touch /tmp/pwned); "quoted"`

	psk := "price$5`touch /tmp/pwned`\\secret"

	err = persistWifiProfile(path, ssid, "", psk, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	values := map[string]string{}

	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("invalid line %q", line)
		}

		decoded, decodeErr := base64.StdEncoding.DecodeString(value)
		if decodeErr != nil {
			t.Fatalf("decode %s: %v", key, decodeErr)
		}

		values[key] = string(decoded)
	}

	if values["SSID_B64"] != ssid || values["PSK_B64"] != psk {
		t.Fatalf("round trip = %#v", values)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o600 {
		t.Fatalf("wifi profile mode = %v, want 0600", info.Mode().Perm())
	}

	got, err := os.ReadFile(victim)
	if err != nil || string(got) != "keep" {
		t.Fatalf("victim = %q, %v; want unchanged", got, err)
	}

	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("wifi profile = %v, %v; want a regular file", info, err)
	}
}

func TestRemoveStalePluginsOnlyRemovesPluginDirectory(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	plugins := filepath.Join(home, "plugins")

	err := os.MkdirAll(plugins, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(plugins, "stale"), []byte("x"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	keep := filepath.Join(home, "presets.json")

	err = os.WriteFile(keep, []byte("[]"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = removeStalePlugins(home)
	if err != nil {
		t.Fatal(err)
	}

	_, err = os.Stat(plugins)
	if !os.IsNotExist(err) {
		t.Fatalf("plugins directory remains: %v", err)
	}

	_, err = os.Stat(keep)
	if err != nil {
		t.Fatalf("sibling state removed: %v", err)
	}
}

func TestFactoryResetRemovesPersistentStateAndClearsWifi(t *testing.T) {
	t.Parallel()

	persistent := t.TempDir()

	home := filepath.Join(persistent, "soundtap")

	err := os.Mkdir(home, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	wifi := filepath.Join(persistent, "wifi.conf")
	for _, path := range []string{
		filepath.Join(home, "presets.json"),
		filepath.Join(home, "presets.json.settings"),
		filepath.Join(home, "presets.json.settings.corrupt"),
		filepath.Join(home, "presets.json.settings.corrupt.1"),
		filepath.Join(home, "presets.json.corrupt"),
		filepath.Join(home, ".sessions"),
		filepath.Join(home, "recent.json"),
		filepath.Join(home, "recent.json.corrupt"),
		filepath.Join(home, "favorites.json"),
		filepath.Join(home, "favorites.json.corrupt.1"),
		filepath.Join(home, "podcasts.json"),
		filepath.Join(home, "podcasts.json.corrupt"),
		filepath.Join(home, "scenes.json"),
		filepath.Join(home, "outputs.json"),
		filepath.Join(home, "outputs.json.corrupt"),
		filepath.Join(home, "outputs.json.corrupt.1"),
		filepath.Join(home, "multiroom-enabled"),
		filepath.Join(home, "multiroom-server"),
		filepath.Join(home, "multiroom-server.id"),
		filepath.Join(home, "multiroom-leading"),
		filepath.Join(home, "paired-clients.json"),
		filepath.Join(home, "paired-clients.json.corrupt"),
		wifi,
		wifi + ".good",
		wifi + ".known",
		wifi + ".corrupt",
		wifi + ".corrupt.1",
		filepath.Join(home, ".presets.json.settings.tmp-123456"),
		filepath.Join(home, ".presets.json.tmp-1"),
		filepath.Join(persistent, ".wifi.conf.tmp-987"),
		filepath.Join(persistent, ".wifi.conf.known.tmp-42"),
		// Logs and caches that name the owner before, their networks and stations.
		filepath.Join(home, "tunein-streams.json"),
		filepath.Join(home, "hostname"),
		filepath.Join(home, "panic.log"),
		filepath.Join(home, "current-boot.log"),
		filepath.Join(home, "previous-boot.log"),
		filepath.Join(home, "previous-boot.1.log"),
		filepath.Join(home, "previous-boot.2.log"),
		filepath.Join(persistent, "soundtap-boot.log"),
		filepath.Join(persistent, "soundtap-netfail.log"),
	} {
		err := os.WriteFile(path, []byte("SYNTHETIC-SECRET"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, path := range []string{
		filepath.Join(home, "plugins", "stale"),
		filepath.Join(home, "snapserver", "server.json"),
		filepath.Join(home, "last-boot", "console-ramoops-0"),
		filepath.Join(persistent, "BoseApp-Persistence", "1", "NetworkProfiles.xml"),
		filepath.Join(persistent, "spotify", "system", "credentials.json"),
		filepath.Join(persistent, "bluetooth", "adapter", "device", "info"),
		filepath.Join(persistent, "bluealsa", "00:11:22:33:44:55"),
	} {
		err := os.MkdirAll(filepath.Dir(path), 0o755)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(path, []byte("x"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	restarted := false

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	factoryReset(t.Context(), home, wifi, nil, log, func() { restarted = true })

	for _, path := range []string{
		filepath.Join(home, "presets.json"),
		filepath.Join(home, "presets.json.settings"),
		filepath.Join(home, "presets.json.settings.corrupt"),
		filepath.Join(home, "presets.json.settings.corrupt.1"),
		filepath.Join(home, "presets.json.corrupt"),
		filepath.Join(home, ".sessions"),
		filepath.Join(home, "recent.json"),
		filepath.Join(home, "recent.json.corrupt"),
		filepath.Join(home, "favorites.json"),
		filepath.Join(home, "favorites.json.corrupt.1"),
		filepath.Join(home, "podcasts.json"),
		filepath.Join(home, "podcasts.json.corrupt"),
		filepath.Join(home, "scenes.json"),
		filepath.Join(home, "outputs.json"),
		filepath.Join(home, "outputs.json.corrupt"),
		filepath.Join(home, "outputs.json.corrupt.1"),
		filepath.Join(home, "plugins"),
		filepath.Join(home, "snapserver"),
		filepath.Join(home, "multiroom-enabled"),
		filepath.Join(home, "multiroom-server"),
		filepath.Join(home, "multiroom-server.id"),
		filepath.Join(home, "multiroom-leading"),
		filepath.Join(home, "paired-clients.json"),
		filepath.Join(home, "paired-clients.json.corrupt"),
		filepath.Join(persistent, "spotify"),
		wifi + ".good",
		wifi + ".known",
		wifi + ".corrupt",
		wifi + ".corrupt.1",
		filepath.Join(home, ".presets.json.settings.tmp-123456"),
		filepath.Join(home, ".presets.json.tmp-1"),
		filepath.Join(persistent, ".wifi.conf.tmp-987"),
		filepath.Join(persistent, ".wifi.conf.known.tmp-42"),
		filepath.Join(home, "tunein-streams.json"),
		filepath.Join(home, "hostname"),
		filepath.Join(home, "panic.log"),
		filepath.Join(home, "last-boot"),
		filepath.Join(home, "current-boot.log"),
		filepath.Join(home, "previous-boot.log"),
		filepath.Join(home, "previous-boot.1.log"),
		filepath.Join(home, "previous-boot.2.log"),
		filepath.Join(persistent, "soundtap-boot.log"),
		filepath.Join(persistent, "soundtap-netfail.log"),
	} {
		_, err := os.Stat(path)
		if !os.IsNotExist(err) {
			t.Errorf("%s remains after reset: %v", path, err)
		}
	}
	// Bose's own files stay for the way back to Bose's software (ADR 0129).
	_, statErr := os.Stat(filepath.Join(persistent, "BoseApp-Persistence", "1", "NetworkProfiles.xml"))
	if statErr != nil {
		t.Errorf("stock's files went with the reset: %v", statErr)
	}

	if !restarted {
		t.Fatal("factory reset did not request a daemon restart")
	}

	data, readErr := os.ReadFile(wifi)
	if readErr != nil || string(data) != "SSID_B64=\nPSK_B64=\n" {
		t.Fatalf("Wi-Fi reset override = %q, %v", data, readErr)
	}

	for _, dir := range []string{"bluetooth", "bluealsa"} {
		entries, err := os.ReadDir(filepath.Join(persistent, dir))
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s state directory = %v, %v; want empty", dir, entries, err)
		}
	}
}

func TestMaintainIPClearsLostRoute(t *testing.T) {
	t.Parallel()

	speaker := speakerstate.New()
	speaker.SetIP("192.0.2.10")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		maintainIPWith(ctx, speaker, nil, "test", noMDNSService(), slog.New(slog.NewTextHandler(os.Stderr, nil)),
			time.Millisecond, ipWatch{lookup: func() string { return "" }, moved: func() {}, silent: false})
		close(done)
	}()

	for deadline := time.Now().Add(5 * time.Second); speaker.StatusSnapshot().IP != "" && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}

	cancel()
	<-done

	if got := speaker.StatusSnapshot().IP; got != "" {
		t.Fatalf("stale IP remains after route loss: %q", got)
	}
}

// After a rejoin on another network the new address shows within about a second, not
// after a whole slow refresh with the old network's address still reported. A development
// run, so no responder is handed to the nil web server.
func TestMaintainIPFollowsARejoinSoon(t *testing.T) {
	t.Parallel()

	old, next := "10.42.0.105", "192.0.2.126"

	var lookups atomic.Int32

	speaker := speakerstate.New()
	speaker.SetIP(old)

	go maintainIPWith(t.Context(), speaker, nil, "test", noMDNSService(), slog.New(slog.DiscardHandler),
		ipRefreshInterval, ipWatch{lookup: func() string {
			if lookups.Add(1) == 1 {
				return old // the first read, before the rejoin
			}

			return next
		}, moved: func() {}, silent: true})

	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if speaker.StatusSnapshot().IP == next {
			return
		}
	}

	t.Fatalf("ip still %q 2 s after the rejoin", speaker.StatusSnapshot().IP)
}

// Each new address, and only a new one, sends the UPnP renderer's byebye and alive round:
// a controller then follows the speaker to its new LOCATION at once. A development run, so
// no responder is handed to the nil web server.
func TestMaintainIPAnnouncesEachNewAddress(t *testing.T) {
	t.Parallel()

	var lookups, moves atomic.Int32

	speaker := speakerstate.New()
	speaker.SetIP("")

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		maintainIPWith(ctx, speaker, nil, "test", noMDNSService(), slog.New(slog.DiscardHandler),
			time.Millisecond, ipWatch{lookup: func() string {
				// The first lease, a few unchanged reads, then a new lease.
				if lookups.Add(1) <= 5 {
					return "192.0.2.10"
				}

				return "192.0.2.11"
			}, moved: func() { moves.Add(1) }, silent: true})
	}()

	for deadline := time.Now().Add(2 * time.Second); lookups.Load() < 20 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}

	cancel()
	<-done

	if got := moves.Load(); got != 2 {
		t.Fatalf("announced %d times for two new addresses", got)
	}
}

// A speaker without an address keeps asking, whatever the normal interval.
func TestMaintainIPAsksSoonWithoutAddress(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	asked := make(chan struct{}, 8)
	lookup := func() string {
		asked <- struct{}{}

		return ""
	}
	sp := speakerstate.New()

	sp.SetIP("")
	go maintainIPWith(ctx, sp, nil, "test", noMDNSService(), slog.New(slog.NewTextHandler(os.Stderr, nil)),
		time.Hour, ipWatch{lookup: lookup, moved: func() {}, silent: false})

	for range 2 {
		select {
		case <-asked:
		case <-time.After(3 * time.Second):
			t.Fatal("no second lookup while the address is missing")
		}
	}
}

// A save still in flight when the reset runs (the shutdown's last volume) must not
// write the deleted settings back.
func TestFactoryResetBlocksLateSettingsWrite(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "soundtap")

	path := filepath.Join(home, "presets.json.settings")

	err := os.MkdirAll(home, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	set := settings.Open(path)

	err = set.SetName("Kitchen")
	if err != nil {
		t.Fatal(err)
	}

	factoryReset(t.Context(), home, filepath.Join(t.TempDir(), "wifi.conf"), nil,
		slog.New(slog.DiscardHandler), func() {}, set)

	err = set.SetAudio(settings.Audio{Volume: 30, Bass: 0, HasVolume: true, AutoOff: 0})
	if !errors.Is(err, settings.ErrClosed) {
		t.Fatalf("late write err = %v, want ErrClosed", err)
	}

	_, err = os.Stat(path)
	if !os.IsNotExist(err) {
		t.Fatalf("settings file recreated after reset: %v", err)
	}
}

// A raw key goes to the Wi-Fi manager as PSK_HEX: as a passphrase the supplicant would derive another key.
func TestPersistWifiProfileKeepsARawKeyRaw(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "wifi.conf")

	key := strings.Repeat("ab", 32)

	err := persistWifiProfile(path, "Home", "", key, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(data), "\nPSK_B64=\nPSK_HEX="+key+"\n") {
		t.Errorf("wifi.conf = %q", data)
	}
}

// noMDNSService is a service with nothing to announce: a test's speaker has no name on the LAN.
func noMDNSService() mdns.Service {
	return mdns.Service{ID: "", Model: "", Firmware: "", API: 0, Port: 0}
}
