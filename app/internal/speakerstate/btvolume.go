// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import "context"

// maxBluetoothRaise is the most one phone volume event may raise the level. AVRCP absolute
// volume is a level, not a step, so a stale or bogus 127 would otherwise go straight to 100;
// a phone's own step is about 6 levels (16 steps), well inside it.
const maxBluetoothRaise = 10

// SetBluetoothVolume sets the level a phone asked for over AVRCP absolute volume, but only
// while the stored level is still expected, the one bt.sh last saw: a speaker key or the app
// that moved it since wins, and ok is false. The phone raises the level by at most
// maxBluetoothRaise, and not at all with noRaise (the first phone event of a connection);
// lowering is never limited. While muted a raise unmutes and a lower level is stored for the
// unmute, as stock. It returns the level set.
//
//nolint:revive // flag-parameter: noRaise is the request's own field
func (s *Speaker) SetBluetoothVolume(ctx context.Context, expected, level int, noRaise bool) (int, bool, error) {
	err := live(ctx)
	if err != nil {
		return 0, false, err
	}

	s.lock()

	if s.volume != expected {
		s.unlock()

		return 0, false, nil
	}

	highest := expected + maxBluetoothRaise
	if noRaise {
		highest = expected
	}

	level = clamp(level, 0, min(highest, maxVolume))
	before := s.outputLocked()
	unmute := s.muted && level > s.volume // turning it up is asking to hear it
	changed := level != s.volume || unmute
	s.volume, s.muted = level, s.muted && !unmute
	notify := s.onPlayChange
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
