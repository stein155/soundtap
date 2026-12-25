// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/sleeptimer"
	"github.com/stein155/soundtap/app/internal/snapcast"
)

// The sleep fade's other devices: AirPlay and Cast outputs (ADRs 0152, 0153) and other
// Snapcast devices (ADR 0151). They play the mix before this speaker's volume, on every
// model, so the fade turns each down by its own volume, as it does a follower, and gives it
// its level back after standby, under the same rules: one set or muted by hand meanwhile
// drops out.

// errNoMultiroom is a Snapcast device's volume asked of a speaker without snapserver.
var errNoMultiroom = errors.New("no multiroom")

// deviceLevels is the volume of every other device that plays along with this speaker, by
// its row id: an output that is on, a Snapcast device in this speaker's group. None while
// the speaker follows another: its outputs rest then, and its group is its leader's.
func (s *Server) deviceLevels(ctx context.Context) map[string]snapcast.Volume {
	levels := map[string]snapcast.Volume{}
	if s.following() {
		return levels
	}

	var rows []multiroom.Client
	if s.outputs != nil {
		rows = s.outputs.Rows()
	}

	if s.multiroom != nil {
		sctx, cancel := context.WithTimeout(ctx, sleepPeerTimeout)
		status, err := s.multiroom.GetStatus(sctx)

		cancel()

		if err == nil {
			rows = append(rows, s.multiroomRows(status)...)
		}
	}

	for i := range rows {
		if row := &rows[i]; row.Kind != multiroom.KindSoundTap && row.Member {
			levels[row.ID] = snapcast.Volume{Percent: row.Percent, Muted: row.Muted}
		}
	}

	return levels
}

// fadeDevices is the other devices the fade starts from: each that plays along, unmuted and
// above 0.
func (s *Server) fadeDevices(ctx context.Context) map[string]*fadedLevel {
	devices := map[string]*fadedLevel{}

	for id, level := range s.deviceLevels(ctx) {
		if !level.Muted && level.Percent > 0 {
			devices[id] = &fadedLevel{from: level.Percent, at: level.Percent, tried: level.Percent}
		}
	}

	return devices
}

// stepDevices sets each faded device to its level with left of span to go, as stepPeerFade
// does a follower. A device that is not listed this time (snapserver did not answer) is
// tried again next step.
func (s *Server) stepDevices(ctx context.Context, devices map[string]*fadedLevel, left, span time.Duration) {
	if len(devices) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sleepPeerTimeout)
	defer cancel()

	levels := s.deviceLevels(ctx)

	for row, device := range devices {
		next := sleeptimer.FadeLevel(device.from, left, span)
		level, listed := levels[row]

		switch {
		case next == device.at || !listed:
		case level.Muted || !device.ours(level.Percent):
			delete(devices, row) // set or muted by hand: no more steps, no restore
		default:
			device.at, device.tried = level.Percent, next
			if s.setDeviceVolume(ctx, row, next) == nil {
				device.at = next
			}
		}
	}
}

// sleepSettleShare is how long a restore after standby waits before it turns the devices
// back up, in parts of the timer's minute: a sixth, 10 s.
const sleepSettleShare = 6

// restoreDevices gives each faded device its level back if it still has the fade's. After
// standby it first waits: a device plays the mix a second or more late (snapserver's
// buffer, the leader's delay for an output, a Cast device's own buffer), and turned up at
// once it would play the last of the music it still holds at the old level.
func (s *Server) restoreDevices(ctx context.Context, devices map[string]*fadedLevel) {
	if len(devices) == 0 {
		return
	}

	if s.inStandby(ctx) {
		safego.Go("sleep.restore", func() {
			time.Sleep(s.sleepMinute() / sleepSettleShare)
			s.giveDevices(ctx, devices)
		})

		return
	}

	s.giveDevices(ctx, devices)
}

// giveDevices is restoreDevices once the devices may be turned up.
func (s *Server) giveDevices(ctx context.Context, devices map[string]*fadedLevel) {
	ctx, cancel := context.WithTimeout(ctx, sleepRestoreTimeout)
	defer cancel()

	levels := s.deviceLevels(ctx)

	// An output switched off since, or hung up on by its device, keeps the level the fade
	// left it at for the next time it plays: it gets its own back as well. So does one that
	// rests because this speaker follows another since: its level is still this speaker's.
	if s.outputs != nil {
		rows := s.outputs.Rows()
		for i := range rows {
			row := &rows[i]
			if _, listed := levels[row.ID]; !listed {
				levels[row.ID] = snapcast.Volume{Percent: row.Percent, Muted: row.Muted}
			}
		}
	}

	for row, device := range devices {
		level, listed := levels[row]
		if !listed || level.Muted || !device.ours(level.Percent) || level.Percent == device.from {
			continue
		}

		err := s.setDeviceVolume(ctx, row, device.from)
		if err != nil {
			s.log.Info("sleep timer: device volume not given back", "device", row, "err", err)
		}
	}
}

// setDeviceVolume sets a device's own volume, unmuted, as the Group page's slider does.
func (s *Server) setDeviceVolume(ctx context.Context, row string, percent int) error {
	if s.isOutput(row) {
		return s.outputs.SetVolume(ctx, row, percent, false) //nolint:wrapcheck // the caller says what it was for
	}

	if s.multiroom == nil {
		return errNoMultiroom
	}

	_, err := multiroom.SetVolume(ctx, s.groupEnv(), row, snapcast.Volume{Percent: percent})

	return err //nolint:wrapcheck // as above
}
