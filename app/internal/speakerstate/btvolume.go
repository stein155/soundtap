// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import "context"

// The most one phone volume event may raise the level. AVRCP absolute volume is a level,
// not a step, so a stale or bogus 127 would otherwise go straight to 100. A slider dragged
// fast moves by up to maxBluetoothRaise per event; the first event of a connection or a
// stream resume by one phone step at most (an iPhone's is about 6 levels), so a deliberate
// Vol+ counts and a phone left at 100% does not blast the room.
const (
	maxBluetoothRaise      = 10
	maxFirstBluetoothRaise = 5
)

// SetBluetoothVolume sets the level a phone asked for over AVRCP absolute volume, but only
// while the stored level is still expected, the one bt.sh last saw: a speaker key or the app
// that moved it since wins, and ok is false. The raise is capped (see maxBluetoothRaise),
// lowering never. A raise ends a mute and a lower level is stored for the unmute, as
// SetVolume. It returns the level set.
//
//nolint:revive // flag-parameter: first is the request's own field
func (s *Speaker) SetBluetoothVolume(ctx context.Context, expected, level int, first bool) (int, bool, error) {
	raise := maxBluetoothRaise
	if first {
		raise = maxFirstBluetoothRaise
	}

	return s.writeVolumeIf(ctx, raiseFromStored, func(stored int) (int, bool) {
		return min(level, stored+raise), stored == expected
	})
}
