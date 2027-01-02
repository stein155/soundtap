// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/btctl"
	"github.com/stein155/soundtap/app/internal/rootd"
	"github.com/stein155/soundtap/app/internal/web"
)

// factoryReset returns the speaker to an out-of-box state: presets, settings and
// Wi-Fi credentials go, and it comes back up hosting the setup AP.
//
// Everything it removes lives inside the writable state dir or is the one Wi-Fi
// file beside it — deliberately nothing that touches the NAND layout. Per the boot
// contract the persistent volume is never reformatted, and doing so here would turn
// a recovery gesture into a way to brick the speaker.
//
// Failures are logged and the rest still runs so one stale file cannot block setup mode.
// stores are closed before anything is deleted, so no save still in flight (the
// shutdown's last volume, a preset write) can recreate a file the reset removed.
// helper is soundtap-root (rootHelper), nil when soundtapd does the work itself.
func factoryReset(
	ctx context.Context, home, wifiConf string, helper *rootd.Client, log *slog.Logger, terminate func(),
	stores ...io.Closer,
) {
	log.Warn("factory reset requested")
	// Before anything goes: a reset is not the first start after an install from stock, and
	// the next install from stock is one again (stockResetMarker).
	err := markStockReset(home)
	if err != nil {
		log.Error("factory reset: record the reset for the next install from stock", "err", err)
	}

	// The callers' stores include the stream cache: a station resolved meanwhile would
	// write its file back.
	closeResetStores(stores, log)

	persistentRoot := filepath.Dir(home)
	paths := []string{
		filepath.Join(home, "presets.json"),
		filepath.Join(home, "api-token"),
		filepath.Join(home, "presets.json.tmp"),
		filepath.Join(home, "presets.json.settings"),
		filepath.Join(home, "presets.json.settings.tmp"),
		filepath.Join(home, "recent.json"), // listening history is the owner's
		filepath.Join(home, "favorites.json"),
		filepath.Join(home, "selftest.json"), // a notice for the owner before
		filepath.Join(home, "podcasts.json"),
		filepath.Join(home, "scenes.json"),
		filepath.Join(home, stockPendingName), // stock's presets must not come back after a reset
		filepath.Join(home, ".sessions"),
		filepath.Join(home, ".sessions.tmp"),
		filepath.Join(home, "plugins"),
		filepath.Join(home, "snapserver"),
		filepath.Join(snapserverDataDir, snapserverState), // live copy; soundtapd restarts, no reboot
		filepath.Join(home, "multiroom-enabled"),
		filepath.Join(home, "multiroom-server"),    // or it boots back into its old group
		filepath.Join(home, "multiroom-server.id"), // older builds' device id of that group's leader
		filepath.Join(home, "multiroom-leading"),   // or it counts as a group's leader for a while
		filepath.Join(home, "paired-clients.json"), // or the old owner's tokens skip the press
		filepath.Join(home, "tunein-streams.json"), // the stations it played
		filepath.Join(home, "outputs.json"),        // the owner's other speakers
		filepath.Join(home, "soloist"),             // Spotify's player and the owner's key to it
		filepath.Join(home, "hostname"),            // the old name; the next start writes the new one
		wifiConf + ".good",
		wifiConf + ".known", // every saved network goes, not just the current one
	}
	// The logs name the networks, addresses and speakers of the owner before: soundtapd's
	// own, and the init script's copies of earlier boots, which are root's but in this
	// directory, so soundtapd may remove them. The init script's traces on the volume and
	// its RAM log, which it saves here again, are emptied below (rootd.ClearLogs).
	paths = append(paths, resetLogs(home)...)

	onSpeaker := filepath.Clean(home) == filepath.Join(persistentRoot, "soundtap")
	if onSpeaker {
		clearBluetoothPairings(context.WithoutCancel(ctx), log) // a reset is not cut short
	}
	// Spotify's and BlueZ's state belongs to other users: soundtap-root removes and
	// recreates it when soundtapd runs as its own (ADR 0066).
	foreign := onSpeaker && helper == nil
	if foreign {
		paths = append(paths, filepath.Join(persistentRoot, "spotify"))
		for _, dir := range bluetoothStateDirs() {
			paths = append(paths, filepath.Join(persistentRoot, dir))
		}

		ramLog := "" // a test's volume is no speaker's: the host's /tmp stays as it is
		if persistentRoot == "/mnt/nv" {
			ramLog = rootd.RAMLog
		}

		logErr := rootd.ClearLogs(persistentRoot, ramLog)
		if logErr != nil {
			log.Error("factory reset: the init script's logs", "err", logErr)
		}
	}

	if onSpeaker && helper != nil {
		foreignErr := helper.ResetForeignState()
		if foreignErr != nil {
			log.Error("factory reset: Spotify and Bluetooth state", "err", foreignErr)
		}
	}

	removeResetPaths(paths, log)
	removeAtomicTemps(append(paths, wifiConf), log)
	removeResetQuarantine(home, log)
	removeWifiQuarantine(wifiConf, log)

	if foreign {
		recreateBluetoothStateDirs(persistentRoot, log)
	}

	err = enterSetupMode(wifiConf)
	if err != nil {
		log.Error("factory reset: enter setup mode", "err", err)
	}

	log.Warn("factory reset complete: restarting into setup mode")
	terminate()
}

// resetLogs are the logs in soundtapd's home a factory reset removes: the last panic, how
// the last boot ended, and the init script's saved logs of this and the last three boots.
func resetLogs(home string) []string {
	names := []string{
		web.PanicLogName, web.LastBootDir, web.LastBootDir + ".new",
		"current-boot.log", "current-boot.log.tmp",
		"previous-boot.log", "previous-boot.1.log", "previous-boot.2.log",
	}
	out := make([]string, 0, len(names))

	for _, name := range names {
		out = append(out, filepath.Join(home, name))
	}

	return out
}

// closerFunc is a close function as an io.Closer, for a factory reset's stores.
type closerFunc func() error

// Close calls f.
func (f closerFunc) Close() error { return f() }

// closeResetStores closes the stores before their files go.
func closeResetStores(stores []io.Closer, log *slog.Logger) {
	for _, store := range stores {
		err := store.Close()
		if err != nil {
			log.Warn("factory reset: close store", "err", err) // its file is removed below anyway
		}
	}
}

// removeResetPaths removes every path a factory reset clears; a failure is logged and the
// rest still goes.
func removeResetPaths(paths []string, log *slog.Logger) {
	for _, path := range paths {
		err := os.RemoveAll(path)
		if err != nil {
			log.Error("factory reset: remove", "path", path, "err", err)
		}
	}
}

// removeResetQuarantine removes the corrupt copies Open moved aside: they hold the same
// data as the stores themselves.
func removeResetQuarantine(home string, log *slog.Logger) {
	for _, name := range []string{
		"presets.json.settings", "presets.json", "recent.json", "favorites.json", "podcasts.json", "scenes.json",
		"outputs.json", "paired-clients.json",
	} {
		err := atomicjson.RemoveQuarantine(filepath.Join(home, name))
		if err != nil {
			log.Error("factory reset: remove corrupt copies", "store", name, "err", err)
		}
	}
}

// removeWifiQuarantine removes the damaged wifi.conf the Wi-Fi manager moved aside: it may
// still hold the name or the key of the owner's network.
func removeWifiQuarantine(wifiConf string, log *slog.Logger) {
	err := atomicjson.RemoveQuarantine(wifiConf)
	if err != nil {
		log.Error("factory reset: remove corrupt copies", "store", "wifi.conf", "err", err)
	}
}

// recreateBluetoothStateDirs puts back the emptied directories the /var/lib links point at.
func recreateBluetoothStateDirs(persistentRoot string, log *slog.Logger) {
	for _, dir := range bluetoothStateDirs() {
		err := os.MkdirAll(filepath.Join(persistentRoot, dir), bluetoothStateDirMode)
		if err != nil {
			log.Error("factory reset: recreate Bluetooth state directory", "dir", dir, "err", err)
		}
	}
}

// removeAtomicTemps deletes what an interrupted atomicjson.WriteFile leaves in the directory
// of each path (".<name>.tmp-<random>"): it can be a complete copy of the credentials the
// reset is meant to clear.
func removeAtomicTemps(paths []string, log *slog.Logger) {
	dirs := map[string]bool{}

	for _, path := range paths {
		dir := filepath.Dir(path)
		if dirs[dir] {
			continue
		}

		dirs[dir] = true

		err := atomicjson.CleanTemps(dir)
		if err != nil {
			log.Error("factory reset: remove temp files", "dir", dir, "err", err)
		}
	}
}

// atomicStateDirs are the directories on /mnt/nv soundtapd writes with atomicjson: home, the
// volume above it (wifi.conf and its companions), snapserver's kept state and the codec
// script's directory, where an earlier build's settings restore wrote and may have left a temp
// file.
func atomicStateDirs(home string) []string {
	return []string{home, filepath.Dir(home), layoutFor(home).snapserverKeepDir, filepath.Join(home, "codec")}
}

// cleanAtomicTemps removes, at start and before anything writes, what writes a power cut
// interrupted left in atomicStateDirs. An interrupted firmware upload's can be several
// megabytes, on a volume of a few dozen.
func cleanAtomicTemps(home string, log *slog.Logger) {
	for _, dir := range atomicStateDirs(home) {
		err := atomicjson.CleanTemps(dir)
		if err != nil {
			log.Warn("remove interrupted writes", "dir", dir, "err", err)
		}
	}
}

// bluetoothStateDirMode keeps BlueZ's and bluealsa's state to their own users.
const bluetoothStateDirMode = 0o700

// bluetoothAskTimeout bounds one exchange with BlueZ over D-Bus.
const bluetoothAskTimeout = 5 * time.Second

// bluetoothStateDirs live under /mnt/nv behind /var/lib links: BlueZ's pairings and
// bluealsa's per-device volumes. A reset empties both and leaves the links' targets.
func bluetoothStateDirs() []string { return []string{"bluetooth", "bluealsa"} }

// clearBluetoothPairings removes every pairing BlueZ holds, within bluetoothAskTimeout of
// parent.
func clearBluetoothPairings(parent context.Context, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(parent, bluetoothAskTimeout)
	defer cancel()

	for _, device := range pairedBluetoothDevices(ctx) {
		err := btctl.Remove(ctx, bluetoothBus, device)
		if err != nil {
			log.Warn("factory reset: remove Bluetooth pairing", "address", device.Address, "err", err)
		}
	}
}

// pairedBluetoothDevices lists BlueZ's paired devices; nil when BlueZ cannot be asked.
func pairedBluetoothDevices(ctx context.Context) []btctl.Device {
	ctx, cancel := context.WithTimeout(ctx, bluetoothAskTimeout)
	defer cancel()

	return btctl.Paired(ctx, bluetoothBus)
}

func removeStalePlugins(home string) error {
	err := os.RemoveAll(filepath.Join(home, "plugins"))
	if err != nil {
		return fmt.Errorf("plugins: %w", err)
	}

	return nil
}

// retiredFiles are names in soundtapd's home that nothing reads any more, removed at every
// start: allow-unsigned switched on unsigned uploads on an alpha image, before every upload
// behind the press on the speaker took one, on every profile (ADR 0048).
func retiredFiles() []string { return []string{"allow-unsigned"} }

// removeRetiredFiles removes retiredFiles from home and leaves everything else alone.
func removeRetiredFiles(home string) error {
	var errs []error

	for _, name := range retiredFiles() {
		err := os.Remove(filepath.Join(home, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}
