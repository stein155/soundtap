// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"cmp"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/stein155/soundtap/app/internal/hw/model"
)

// Amp is the amplifier's mute and power lines.
type Amp struct {
	modelName string
	mute      string // value file of the mute line (1=unmuted); "" when the model has none
	power     string // value file of the amp enable line (1=powered); "" when not runtime-controlled

	// muteState caches the last value written to the mute GPIO. trackOwnership calls
	// SetMute 20 times a second forever; re-writing an unchanged value was 20 sysfs
	// open/write/close cycles per second, and — when the GPIO path is wrong — 20 warning
	// lines per second into the RAM-backed log. 0 = unknown, 1 = muted, 2 = unmuted.
	muteState atomic.Int32
	// powerState caches the ST20 amp-enable line. 0 = unknown, 1 = off, 2 = on.
	powerState atomic.Int32
	powerMu    sync.Mutex
	// gpioRoot is the sysfs GPIO tree the ST20's lines are found in: "" on the speaker
	// (the package's gpioRoot), a fake one in a test.
	gpioRoot string
}

// The cached states of muteState and powerState; 0, the zero value, is unknown.
const (
	muteOn   int32 = 1
	muteOff  int32 = 2
	powerOff int32 = 1
	powerOn  int32 = 2
)

// The ST20's amplifier lines, as offsets into GPIO bank 1.
const (
	st20MuteOffset  = 17
	st20PowerOffset = 23
)

// sysfsAttrMode is the mode os.WriteFile would give an attribute it created; sysfs
// attributes already exist, so it only matters for the test trees.
const sysfsAttrMode = 0o644

// NewAmp drives the mute and power value files of the model named modelName; "" is a
// line the model does not have. The ST20's lines are found by bank at run time unless
// MUTE_GPIO or AMP_POWER_GPIO names them.
func NewAmp(modelName, mute, power string) *Amp {
	return &Amp{
		modelName:  modelName,
		mute:       mute,
		power:      power,
		muteState:  atomic.Int32{},
		powerState: atomic.Int32{},
		powerMu:    sync.Mutex{},
		gpioRoot:   "",
	}
}

// HasPower reports whether the amplifier's power is runtime-controlled.
func (a *Amp) HasPower() bool { return a.power != "" }

// Powered reports whether the power line was last set on; false on a model without one.
func (a *Amp) Powered() bool { return a.powerState.Load() == powerOn }

// SetMute mutes or unmutes the amplifier, writing only a change.
//
//nolint:revive // flag-parameter: soundtapd's exported call, muted is the state to set
func (a *Amp) SetMute(muted bool, log *slog.Logger) {
	if os.Getenv("AUDIO_NOINIT") == "1" || a.mute == "" {
		return
	}

	want := muteOff

	level := "1"
	if muted {
		want, level = muteOn, "0"
	}
	// Write first, record afterwards. Swapping the cache before the write meant a failed
	// write still left the cache claiming the line was set: the next identical call short
	// circuits on that cache and never retries, so one transient EIO leaves the amplifier
	// in whatever state it was in, permanently, with the daemon believing otherwise. The
	// worst direction is the one that matters -- believing it is muted while the GPIO is
	// not -- and this is the mute line on a speaker.
	//
	// Load-then-write rather than Swap for the same reason: nothing may be recorded until
	// the hardware has actually taken it.
	if a.muteState.Load() == want {
		return
	}

	err := SysfsWrite(a.MuteLine(), level, log)
	if err != nil {
		// Leave the cache alone. It still holds whatever was last written successfully,
		// which is the truth, and the next call will try again.
		return
	}

	a.muteState.Store(want)
	// One line per edge: the order of mute against source start is what a pop is read from.
	log.Info("amp mute", "muted", muted)
}

// MuteLine is the value file of the mute line.
func (a *Amp) MuteLine() string { return a.resolveST20Line("MUTE_GPIO", a.mute, st20MuteOffset) }

// SetPowered switches the amplifier on or off, writing only a change. It reports whether
// the line is in that state now; a model without the line always is.
//
//nolint:revive // flag-parameter: soundtapd's exported call, powered is the state to set
func (a *Amp) SetPowered(powered bool, log *slog.Logger) bool {
	if os.Getenv("AUDIO_NOINIT") == "1" || a.power == "" {
		return a.power == ""
	}

	want := powerOff

	level := "0"
	if powered {
		want, level = powerOn, "1"
	}

	a.powerMu.Lock()
	defer a.powerMu.Unlock()

	if a.powerState.Load() == want {
		return true
	}

	err := SysfsWrite(a.PowerLine(), level, log)
	if err == nil {
		a.powerState.Store(want)
		log.Info("amp power", "on", powered)

		return true
	}

	return false
}

// PowerLine is the value file of the amp enable line.
func (a *Amp) PowerLine() string {
	return a.resolveST20Line("AMP_POWER_GPIO", a.power, st20PowerOffset)
}

// resolveST20Line is the value file of an ST20 amplifier line, bank 1 pin offset, numbered
// from the bank's sysfs base at run time; elsewhere, or when env overrides it, fallback.
func (a *Amp) resolveST20Line(env, fallback string, offset int) string {
	if os.Getenv(env) != "" || a.modelName != model.ST20 {
		return fallback
	}

	root := cmp.Or(a.gpioRoot, gpioRoot)

	base, err := gpioBankBase(root, gpioBank1Addr)
	if err == nil {
		return filepath.Join(root, fmt.Sprintf("gpio%d/value", base+offset))
	}

	return fallback
}

// unavailableSysfs remembers the attributes already said to be missing.
//
//nolint:gochecknoglobals // SysfsWrite is a free function: the once-per-path memory is per process
var unavailableSysfs sync.Map

// SysfsWrite writes val to a sysfs attribute. A missing attribute is said once per path
// at Info, any other failure at Warn every time.
func SysfsWrite(path, val string, log *slog.Logger) error {
	err := os.WriteFile(path, []byte(val), sysfsAttrMode)
	if err != nil {
		if os.IsNotExist(err) {
			if _, loaded := unavailableSysfs.LoadOrStore(path, struct{}{}); !loaded {
				log.Info("sysfs unavailable", "path", path)
			}

			return fmt.Errorf("sysfs write: %w", err)
		}

		log.Warn("sysfs write", "path", path, "val", val, "err", err)

		return fmt.Errorf("sysfs write: %w", err)
	}

	return nil
}
