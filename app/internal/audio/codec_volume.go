// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import "time"

// CodecVolume sets the codec's own volume, the way the stock firmware does it in the DSP.
// SetGain must not block: on the ST20 the codec is reached over bit-banged SPI.
type CodecVolume interface{ SetGain(gain float64) }

// AppliedCodecVolume is a CodecVolume that reports the gain its last finished write set.
// With one, a clip louder than master waits for the codec to be turned up before its first
// block is mixed (holdForBoostLocked).
type AppliedCodecVolume interface {
	CodecVolume
	Applied() float64
}

// boostHoldMax bounds how long a clip waits for the codec to be turned up. A write that
// never reports back must not swallow the announcement: past this the clip plays anyway.
const boostHoldMax = 2 * time.Second

// holdForBoostLocked reports whether the active clip must wait before its first block is
// mixed. A clip louder than master is written into the PCM at full scale relative to the
// boosted level; mixed before the codec is turned up, it plays at master instead. On an
// ST20 the write is bit-banged at low priority and lands well after the block reaches the
// DAC, and from a muted speaker the first second of a doorbell was silent (2026-12-09).
// Waiting costs the clip that delay at its start, never its sound. m.mu is held.
func (m *Mixer) holdForBoostLocked(now time.Time) bool {
	if m.ann == nil || m.annBegun || m.annGain <= m.master {
		m.annHeldSince = time.Time{}

		return false
	}

	applied, ok := m.codec.(AppliedCodecVolume)
	if !ok || applied.Applied() >= m.annGain*boostReached {
		m.annHeldSince = time.Time{}

		return false
	}

	if m.annHeldSince.IsZero() {
		m.annHeldSince = now
	}

	if now.Sub(m.annHeldSince) >= boostHoldMax {
		m.annHeldSince = time.Time{}

		return false
	}

	return true
}

// boostReached is how close the applied codec gain must come to the clip's: the write
// path quantizes the gain, so an exact match is not guaranteed.
const boostReached = 0.99

// SetCodecVolume moves the master volume into the codec; nil moves it back into the PCM.
// delay reports how long a block written now takes to reach the DAC. Only a GainWriter
// sink plays the PCM at full scale, so another sink keeps the volume in the PCM.
func (m *Mixer) SetCodecVolume(codec CodecVolume, delay func() time.Duration) {
	m.mu.Lock()
	m.codec, m.codecDelay = codec, delay
	m.boostSent, m.boostAt = 0, 0
	master := m.master
	m.mu.Unlock()

	if codec != nil {
		codec.SetGain(master)
	}
}

// codecLevel is what the codec plays at: master, or a louder announcement reaching the DAC.
func (m *Mixer) codecLevel() float64 { return max(m.master, m.boostAt) }

// codecStepLocked is stepInto with the master volume in the codec. It unlocks m.mu.
//
// The PCM carries everything relative: the duck, the hold gate, and an announcement
// against the source. An announcement louder than master needs the codec turned up while
// it plays, and the source turned down by the same ratio in the PCM; that codec change is
// scheduled for when the block reaches the DAC, so the two land together. A volume step
// has no PCM half and goes to the codec at once (SetVolume).
func (m *Mixer) codecStepLocked(dst, tapDst, src, ann []byte) ([]byte, bool) {
	level, boost := m.master, 0.0
	// The boost follows the clip being active, not a block of it being ready: while the clip
	// waits for the codec (holdForBoostLocked) the boost must be asked for, and a clip
	// that stalls for a block must not flip the codec down and up again.
	if m.ann != nil && m.annGain > level {
		level, boost = m.annGain, m.annGain
	}

	srcGain, annGain := 0.0, 0.0
	if level > 0 {
		srcGain = m.curGain * (1 - m.shut) * m.srcTrim * m.master / level
		annGain = m.annGain / level
	}

	// Muted or at 0 the block is silence: the tap gets one of its own, at the gain the
	// source has in the block at any other volume.
	tapGain, tapped := 1.0, len(ann) > 0 && tapDst != nil
	if !tapped {
		tapGain = m.mutedTapGainLocked(m.master, tapDst, src)
		tapped = tapGain > 0
	}

	codec, delay := m.codec, m.codecDelay
	changed := boost != m.boostSent
	m.boostSent = boost
	m.mu.Unlock()

	if changed {
		after := time.Duration(0)
		if delay != nil {
			after = delay()
		}

		time.AfterFunc(after, func() {
			m.mu.Lock()
			if m.codec != codec {
				m.mu.Unlock()

				return
			}

			m.boostAt = boost
			level := m.codecLevel()
			m.mu.Unlock()
			codec.SetGain(level)
		})
	}

	// Before dst is written, as in stepInto: src may be dst.
	if tapped {
		scaleInto(tapDst, src, tapGain)
	}

	if len(ann) == 0 {
		scaleInto(dst, src, srcGain)
	} else {
		mixInto(dst, src, ann, srcGain, annGain)
	}

	return dst, tapped
}
