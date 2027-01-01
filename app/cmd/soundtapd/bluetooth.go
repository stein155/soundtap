// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/bluez"
	"github.com/stein155/soundtap/app/internal/btctl"
	"github.com/stein155/soundtap/app/internal/btout"
	"github.com/stein155/soundtap/app/internal/btstandby"
	"github.com/stein155/soundtap/app/internal/identity"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

// pairedPhone is whether BlueZ lists a paired phone, for the wake into Bluetooth, which asks
// with the speaker's lock held: it reads only what was last asked of BlueZ, never BlueZ, so a
// wedged bluetoothd cannot hold up a power key. BlueZ is asked again on every entry into
// standby, the state a wake leaves. Not BlueZ's tree on disk: that is root's, soundtapd's
// user cannot read it, and a glob of it found no phone, so a wake never went back to
// Bluetooth.
type pairedPhone struct {
	bus    btctl.Bus
	asking sync.Mutex // one ask at a time, so an older answer never lands after a newer one
	paired atomic.Bool
}

// wirePairedPhone asks BlueZ over bus now and on every entry into standby, and gives the
// wake what it last answered.
func wirePairedPhone(ctx context.Context, speaker *speakerstate.Speaker, bus btctl.Bus) *pairedPhone {
	phone := &pairedPhone{bus: bus}

	goSafe("bt-paired", func() { phone.refresh(ctx) })
	speaker.OnStandby(func() { goSafe("bt-paired", func() { phone.refresh(ctx) }) })
	speaker.OnBluetoothPaired(phone.paired.Load)

	return phone
}

func (p *pairedPhone) refresh(ctx context.Context) {
	p.asking.Lock()
	defer p.asking.Unlock()

	ctx, cancel := context.WithTimeout(ctx, bluetoothAskTimeout)
	defer cancel()

	devices := btctl.Paired(ctx, p.bus)
	if devices == nil {
		return // BlueZ could not be asked: the last answer stands
	}

	// A Bluetooth speaker this one plays to is no phone (ADR 0154).
	p.paired.Store(slices.ContainsFunc(devices, func(d btctl.Device) bool {
		return !btOutputAddr(d.Address)
	}))
}

// bluetoothAgent starts soundtapd's BlueZ pairing agent, on a model with Bluetooth (ADR
// 0114), with what it reports wired to speaker and the name names published; nil elsewhere.
// bt.sh starts bluetoothd; the agent waits for it. runDaemon starts the one agent.
func bluetoothAgent(
	ctx context.Context, speaker *speakerstate.Speaker, names identity.NameFiles, log *slog.Logger,
) *bluez.Agent {
	if !onFirmware() || !slices.Contains(board.UserSources, sourceBluetooth) {
		return nil
	}

	var recalling atomic.Bool // one recall of a lost phone at a time

	agent := bluez.New(log.With("comp", "bt-agent"), names.ForBluetooth, bluez.Hooks{
		WantTrack: func() bool { return speaker.StatusSnapshot().Source == sourceBluetooth },
		SetTrack: func(phone string, track bluez.Track) {
			speaker.SetBluetoothTrack(phone, track.Title, track.Artist, track.Album, track.Player)
		},
		PlayerStatus:   speaker.BluetoothStatusChanged,
		PhoneChanged:   speaker.BluetoothPhoneChanged,
		PhoneConnected: btPhoneConnects.add,
		Paired:         func() { goSafe("bt-paired", func() { runBTSource(ctx, "paired", log) }) },
		LinkLost:       func() { recallLostPhone(ctx, speaker, &recalling, log) },
		PhoneLeft: btstandby.WhenPhoneLeft(ctx, speaker,
			func() (bool, bool) { return bluetoothPhoneConnection(ctx) },
			func() bool { return firmwareActive.Load() || bcoUpdating() },
			phoneLeftGrace, log.With("comp", "bt-follow")),
		Output: btOutputAt,
		// A phone started under another source whose stream already runs aside is listened
		// to now; one whose stream is still to come is listened to with that stream.
		PhoneStarted: func() {
			btPhoneStarts.Add(1)

			if speaker.BluetoothPlayed() {
				btEar.Listen(ctx)
			}
		},
	})

	// A phone takes the speaker once its stream carries sound: it claims Bluetooth again
	// (bt-source.sh on), which ClaimBluetoothStream then takes.
	stack := &btout.Stack{Bus: bluetoothBus}
	btEar.wire(stack.HearPhone, speaker.BluetoothListen, func() {
		if speaker.BluetoothHeard() {
			btPhoneHeard.Add(1)
			runBTSource(ctx, "on", log)
		}
	}, log)
	goSafe("bt-freed", func() {
		for {
			changed := speaker.Changed()
			if speaker.BluetoothFreed() {
				btEar.Listen(ctx)
			}

			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
		}
	})

	goSafe("bt-agent", func() { agent.Run(ctx) })

	return agent
}

// errNoBluetoothController is a speaker whose Bluetooth controller is absent or not up yet.
var errNoBluetoothController = errors.New("no Bluetooth controller")

// Bounds on the BlueZ calls: connecting to the system bus, and one pairing window request.
const (
	bluetoothBusTimeout  = 5 * time.Second
	bluetoothPairTimeout = 10 * time.Second
)

// bluetoothBus connects to the system bus for one BlueZ call of the Bluetooth endpoints.
func bluetoothBus(ctx context.Context) (*sysbus.Conn, error) {
	// No controller, no answer: the BlueZ call then waits for bluetoothd until
	// the context runs out, which held every settings page on the ST20 (gen 1,
	// no radio) for ten seconds. Checked per call, because hci_uart loads late.
	if !bluetoothRadio() {
		return nil, errNoBluetoothController
	}

	conn, err := sysbus.Dial(ctx, sysbus.Address, bluetoothBusTimeout)
	if err != nil {
		return nil, fmt.Errorf("system bus: %w", err)
	}

	return conn, nil
}

// bluetoothRadio says whether a Bluetooth controller is up: never on a SoundTouch 20 Series
// I or II, late on the others, where hci_uart loads late.
func bluetoothRadio() bool {
	hci, _ := os.ReadDir("/sys/class/bluetooth")

	return len(hci) > 0
}

// wireBluetoothPresent lets the source keys pick Bluetooth only on a speaker that has it:
// the SoundTouch 20 Series I and II share the ST10's source list but have no radio, and
// their AUX key toggled to a Bluetooth that could not play. Without one, a tap or a hold
// of the source key picks AUX.
func wireBluetoothPresent(speaker *speakerstate.Speaker) {
	if !onFirmware() {
		return
	}

	speaker.BluetoothPresent(func() bool {
		return slices.Contains(board.UserSources, sourceBluetooth) && bluetoothRadio()
	})
}

// wireBluetoothYield registers how Bluetooth gives up the amp when another source takes it
// (yieldBluetooth), on a speaker with Bluetooth.
func wireBluetoothYield() {
	if !onFirmware() || !slices.Contains(board.UserSources, sourceBluetooth) {
		return
	}

	receivers.Register(sourceBluetooth, func() {
		yieldBluetooth(btRoutedMarker, func() { wakeBluetooth(btWakeFIFO) }, btYieldMax)
	}, nil)
}

// wireBluetoothPair returns the pairing action for the Bluetooth key (nil without
// Bluetooth) and hooks selecting Bluetooth up to it.
func wireBluetoothPair(
	ctx context.Context, speaker *speakerstate.Speaker, agent *bluez.Agent, log *slog.Logger,
) func() {
	// The Bluetooth key's press-and-hold opens the pairing window (ADR 0055).
	var btPair func()

	if agent != nil {
		frontPanel.Pairing = agent.Pairing

		btPair = func() {
			cctx, cancel := context.WithTimeout(ctx, bluetoothPairTimeout)
			defer cancel()

			err := agent.Pair(cctx)
			if err != nil {
				log.Warn("bluetooth pairing window", "comp", "bt-pair", "err", err)
			}
		}
	}

	// Selecting Bluetooth with nothing paired opens the pairing window, as stock does:
	// "it will go to pairing mode if the pairing list is empty" (BoseApp 27.0.6).
	if btPair != nil {
		goSafe("bluetoothFollow", func() {
			followBluetooth(ctx, speaker, btPhone{
				pause: func() error { return runBTCtl("pause") },
				play:  func() error { return runBTCtl("play") },
				disconnect: func(keep []dbus.ObjectPath) error {
					cctx, cancel := context.WithTimeout(ctx, transportCommandTimeout)
					defer cancel()

					return agent.DropIdle(cctx, keep) //nolint:wrapcheck // the log says what failed
				},
				heard:     btPhoneHeard.Load,
				started:   btPhoneStarts.Load,
				connected: btPhoneConnects.counts,
				asleep:    func() bool { return speaker.StatusSnapshot().Source == sourceStandby },
			}, btIdleLink, log.With("comp", "bt-follow"))
		})
		speaker.OnBluetoothSelect(func() {
			phones := slices.DeleteFunc(pairedBluetoothDevices(ctx), func(d btctl.Device) bool {
				return btOutputAddr(d.Address)
			})
			if len(phones) == 0 {
				log.Info("bluetooth selected with nothing paired: opening the pairing window", "comp", "bt-pair")
				btPair()

				return
			}
			// Paired phones: call them rather than wait to be found. A phone whose stream runs
			// is connected: calling would only hold bluetoothctl and the processor for some
			// seconds while its sound starts.
			if !speaker.BluetoothStreaming() {
				btReconnect(ctx, log)
			}
		})
		wirePairedPhone(ctx, speaker, bluetoothBus)
	}

	return btPair
}

// btSource is bt-source.sh, which tells soundtapd's /api/source what the phone does.
const btSource = "/opt/soundtap/bt-source.sh"

// btSourceTimeout bounds it: the script retries its post for a few seconds.
const btSourceTimeout = 15 * time.Second

// runBTSource runs bt-source.sh with verb. soundtapd decides whether Bluetooth may take
// the amp, so a refused claim is no error here.
func runBTSource(ctx context.Context, verb string, log *slog.Logger) {
	cctx, cancel := context.WithTimeout(ctx, btSourceTimeout)
	defer cancel()

	err := exec.CommandContext(cctx, btSource, verb).Run()
	if err != nil {
		log.Warn("bluetooth source", "comp", "bt-pair", "verb", verb, "err", err)
	}
}
