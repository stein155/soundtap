// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package audio

import (
	"encoding/binary"
	"math"
	"slices"
)

// resampleTaps is the length of the interpolation filter. With a Kaiser window of beta 6
// it passes up to about 19.4 kHz and rejects images by about 60 dB from about 27.4 kHz.
// Group delay is 11.5 source frames, about 0.24 ms.
const resampleTaps = 24

// resampleHist is how many source frames a block needs from before its start.
const resampleHist = resampleTaps - 1

// The filter's coefficients are Q14: a row sums to q14One.
const (
	q14Bits = 14
	q14One  = 1 << q14Bits
	q14Half = 1 << (q14Bits - 1) // rounds a Q14 sum to the nearest sample
	// q46ToS32Shift takes a Q14 filter sum times a Q32 gain to S32: 14 + 32 - 16.
	q46ToS32Shift = 30
)

// An S32_LE sample is twice an S16_LE one.
const (
	s32Widen       = 2
	s32SampleBytes = s32Widen * bytesPerSamp
	s32FrameBytes  = s32Widen * frameBytes
)

// sampleWidth is the sample format a rateConverter writes.
type sampleWidth int

const (
	widthS16 sampleWidth = iota // S16_LE, the bus format
	widthS32                    // S32_LE, with the gain applied to the filter sum
)

// rateConverter resamples one continuous stereo stream through a polyphase windowed-sinc
// filter. Absolute source positions survive block boundaries, so a block size never
// changes the output.
//
// Linear interpolation was audible as lost treble and as distortion in everything at
// 46875 Hz: -2.9 dB and images at -22 dB in the top octave.
//
// Nothing here divides per sample. On the 32-bit ARM speakers a 64-bit division is a
// runtime call (runtime.int64div), and with three per frame it was 94% of the mixer's
// CPU: ~50% of an ST20 core with nothing playing, and underruns heard as ticks.
type rateConverter struct {
	outRate   int64
	base      int64 // absolute index of src[0]
	pos, frac int64 // output position: source frame pos plus frac/outRate
	histL     [resampleHist]int16
	histR     [resampleHist]int16
	filter    *resampleFilter
	left      []int16 // scratch, holding the history and then the block being converted
	right     []int16
}

// newRateConverter starts a converter from SampleRate to outRate.
func newRateConverter(outRate int64) *rateConverter {
	return &rateConverter{
		outRate: outRate,
	}
}

// Resampler converts one continuous stereo stream of S16_LE from SampleRate down to another
// rate, for an output that takes no other (44100 Hz for AirPlay).
type Resampler struct {
	conv *rateConverter
	buf  []byte
}

// NewResampler converts to rate, which must be below SampleRate.
func NewResampler(rate int) *Resampler {
	return &Resampler{conv: newRateConverter(int64(rate))}
}

// Convert returns src, whole frames, at the Resampler's rate. The result is valid until the
// next call.
func (r *Resampler) Convert(src []byte) []byte {
	// Downsampling never emits more frames than it reads, plus the one carried over.
	size := len(src) + frameBytes
	r.buf = slices.Grow(r.buf[:0], size)[:size]

	return r.conv.convert(r.buf, src)
}

// resampleFilter holds one row of coefficients per phase. frac is always a multiple of
// unit, which makes frac/unit the row and spares a division per sample.
type resampleFilter struct {
	coefs      [][resampleTaps]int16 // Q14, each row sums to exactly 1<<14
	unit, step int32                 // frac per phase; phases to advance per output frame
}

// newResampleFilter designs the filter for outRate. The cutoff sits at outRate's Nyquist,
// so it also keeps what would otherwise fold back when going down in rate.
func newResampleFilter(outRate int64) *resampleFilter {
	gcd := func(a, b int64) int64 {
		for b != 0 {
			a, b = b, a%b
		}

		return a
	}(outRate, SampleRate)
	phases := int(outRate / gcd)
	filter := &resampleFilter{
		coefs: make([][resampleTaps]int16, phases),
		unit:  int32(gcd),
		step:  int32(SampleRate / gcd),
	}
	cutoff := float64(outRate) / SampleRate

	const beta = 6.0

	bessel := func(x float64) float64 { // the modified Bessel function I0
		sum, term := 1.0, 1.0
		for k := 1.0; term > 1e-12*sum; k++ {
			term *= x * x / (4 * k * k)
			sum += term
		}

		return sum
	}

	const half = resampleTaps / 2

	for phaseIndex := range phases {
		phase := float64(phaseIndex) / float64(phases)

		var row [resampleTaps]float64

		total := 0.0

		for tap := range row {
			// Tap k holds source frame pos-22+k, and the output sits at pos+phase-11.
			distance := float64(tap) - (half - 1) - phase

			w := 0.0
			if u := distance / half; u > -1 && u < 1 {
				w = bessel(beta*math.Sqrt(1-u*u)) / bessel(beta)
			}

			row[tap] = cutoff * sinc(cutoff*distance) * w
			total += row[tap]
		}
		// Round the running sum, not each tap, so the row keeps unity gain at DC.
		sum, emitted := 0.0, 0.0
		for k, c := range row {
			sum += c / total * q14One
			q := math.Round(sum - emitted)
			filter.coefs[phaseIndex][k] = int16(q)
			emitted += q
		}
	}

	return filter
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}

	return math.Sin(math.Pi*x) / (math.Pi * x)
}

// firPair runs one row of the filter over the left and the right window at once, written
// out so that one bounds check per channel covers all the taps and each coefficient is
// loaded once for both: most of the cost of playing audio on a speaker. On 32-bit ARM that
// is five instructions a tap for the pair, where a channel at a time took six. Rows sum to
// 1<<14 and their magnitudes stay near twice that, so any S16 input leaves the sum well
// inside int32. At Q15 the worst input could overflow it.
//
//nolint:funlen // written out tap by tap: a loop costs more than the taps
func firPair(row *[resampleTaps]int16, left, right []int16) (int32, int32) {
	left, right = left[:resampleTaps:resampleTaps], right[:resampleTaps:resampleTaps]

	var coef, sumLeft, sumRight int32

	coef = int32(row[0])
	sumLeft += coef * int32(left[0])
	sumRight += coef * int32(right[0])
	coef = int32(row[1])
	sumLeft += coef * int32(left[1])
	sumRight += coef * int32(right[1])
	coef = int32(row[2])
	sumLeft += coef * int32(left[2])
	sumRight += coef * int32(right[2])
	coef = int32(row[3])
	sumLeft += coef * int32(left[3])
	sumRight += coef * int32(right[3])
	coef = int32(row[4])
	sumLeft += coef * int32(left[4])
	sumRight += coef * int32(right[4])
	coef = int32(row[5])
	sumLeft += coef * int32(left[5])
	sumRight += coef * int32(right[5])
	coef = int32(row[6])
	sumLeft += coef * int32(left[6])
	sumRight += coef * int32(right[6])
	coef = int32(row[7])
	sumLeft += coef * int32(left[7])
	sumRight += coef * int32(right[7])
	coef = int32(row[8])
	sumLeft += coef * int32(left[8])
	sumRight += coef * int32(right[8])
	coef = int32(row[9])
	sumLeft += coef * int32(left[9])
	sumRight += coef * int32(right[9])
	coef = int32(row[10])
	sumLeft += coef * int32(left[10])
	sumRight += coef * int32(right[10])
	coef = int32(row[11])
	sumLeft += coef * int32(left[11])
	sumRight += coef * int32(right[11])
	coef = int32(row[12])
	sumLeft += coef * int32(left[12])
	sumRight += coef * int32(right[12])
	coef = int32(row[13])
	sumLeft += coef * int32(left[13])
	sumRight += coef * int32(right[13])
	coef = int32(row[14])
	sumLeft += coef * int32(left[14])
	sumRight += coef * int32(right[14])
	coef = int32(row[15])
	sumLeft += coef * int32(left[15])
	sumRight += coef * int32(right[15])
	coef = int32(row[16])
	sumLeft += coef * int32(left[16])
	sumRight += coef * int32(right[16])
	coef = int32(row[17])
	sumLeft += coef * int32(left[17])
	sumRight += coef * int32(right[17])
	coef = int32(row[18])
	sumLeft += coef * int32(left[18])
	sumRight += coef * int32(right[18])
	coef = int32(row[19])
	sumLeft += coef * int32(left[19])
	sumRight += coef * int32(right[19])
	coef = int32(row[20])
	sumLeft += coef * int32(left[20])
	sumRight += coef * int32(right[20])
	coef = int32(row[21])
	sumLeft += coef * int32(left[21])
	sumRight += coef * int32(right[21])
	coef = int32(row[22])
	sumLeft += coef * int32(left[22])
	sumRight += coef * int32(right[22])
	coef = int32(row[23])
	sumLeft += coef * int32(left[23])
	sumRight += coef * int32(right[23])

	return sumLeft, sumRight
}

// histZero reports whether the filter has nothing left ringing in it.
func (r *rateConverter) histZero() bool {
	var seen int16
	for i := range r.histL {
		seen |= r.histL[i] | r.histR[i]
	}

	return seen == 0
}

func (r *rateConverter) convert(dst, src []byte) []byte {
	return r.resample(dst, src, widthS16, 0)
}

// convertSilence is convert for a block the caller already found all zero, and reports
// whether the output is silence too.
func (r *rateConverter) convertSilence(dst, src []byte) ([]byte, bool) {
	if r.histZero() {
		return r.skipSilence(dst, r.base+int64(len(src)/frameBytes), widthS16), true
	}

	return r.interpolate(dst, src, widthS16, 0), false
}

// resample writes S16_LE, or at widthS32 S32_LE scaled by gainQ32 (gain * 2^32). The S32
// path applies the gain to the full filter sum, so it keeps the resolution that 16-bit
// rounding would throw away at low gain.
func (r *rateConverter) resample(dst, src []byte, width sampleWidth, gainQ32 int64) []byte {
	frames := len(src) / frameBytes

	end := r.base + int64(frames)
	if r.histZero() && AllZero(src) {
		return r.skipSilence(dst, end, width)
	}

	return r.interpolate(dst, src, width, gainQ32)
}

func (r *rateConverter) interpolate(dst, src []byte, width sampleWidth, gainQ32 int64) []byte {
	if r.filter == nil {
		r.filter = newResampleFilter(r.outRate)
	}

	frames := len(src) / frameBytes
	end := r.base + int64(frames)

	total := resampleHist + frames
	if len(r.left) < total {
		r.left, r.right = make([]int16, total), make([]int16, total)
	}

	left, right := r.left[:total], r.right[:total]
	copy(left, r.histL[:])
	copy(right, r.histR[:])

	for i := range frames {
		j := i * frameBytes
		left[resampleHist+i] = int16(binary.LittleEndian.Uint16(src[j:]))
		right[resampleHist+i] = int16(binary.LittleEndian.Uint16(src[j+bytesPerSamp:]))
	}

	coefs, step := r.filter.coefs, r.filter.step
	phases := int32(len(coefs))
	phase := int32(r.frac) / r.filter.unit
	pos, base := r.pos, r.base
	out := 0

	for pos+1 < end {
		// The window ends one frame past pos, as the loop bound promises, and pos never
		// falls more than one frame behind base.
		w := int(pos-base) + 1
		row := &coefs[phase]

		sumLeft, sumRight := firPair(row, left[w:], right[w:])
		if width == widthS32 {
			binary.LittleEndian.PutUint32(dst[out:],
				uint32(saturate32(int64(sumLeft)*gainQ32>>q46ToS32Shift)))
			binary.LittleEndian.PutUint32(dst[out+s32SampleBytes:],
				uint32(saturate32(int64(sumRight)*gainQ32>>q46ToS32Shift)))
			out += s32FrameBytes
		} else {
			binary.LittleEndian.PutUint16(dst[out:], uint16(saturate16(sumLeft)))
			binary.LittleEndian.PutUint16(dst[out+bytesPerSamp:], uint16(saturate16(sumRight)))
			out += frameBytes
		}

		phase += step
		for phase >= phases {
			phase -= phases
			pos++
		}
	}

	r.pos, r.frac = pos, int64(phase)*int64(r.filter.unit)
	if frames > 0 {
		copy(r.histL[:], left[frames:])
		copy(r.histR[:], right[frames:])
		r.base = end
	}

	return dst[:out]
}

// The filter overshoots on material mastered up to full scale, and without these that
// would wrap into a full-scale click.
func saturate32(sum int64) int32 {
	if sum > math.MaxInt32 {
		return math.MaxInt32
	}

	if sum < math.MinInt32 {
		return math.MinInt32
	}

	return int32(sum)
}

// saturate16 takes a Q14 filter sum.
func saturate16(sum int32) int16 {
	sum = (sum + q14Half) >> q14Bits
	if sum > math.MaxInt16 {
		return math.MaxInt16
	}

	if sum < math.MinInt16 {
		return math.MinInt16
	}

	return int16(sum)
}

// skipSilence is resample for an all-zero block: the same number of output frames and
// the same position afterwards, without touching a sample. The mixer writes silence all
// through standby, and interpolating zeros was over half of soundtapd's standby CPU on
// the ST20. Two divisions per block, none per sample.
func (r *rateConverter) skipSilence(dst []byte, end int64, width sampleWidth) []byte {
	// An output is emitted while its position, in 1/outRate frames, is below end-1 frames.
	position := r.pos*r.outRate + r.frac

	frames := int64(0)
	if room := (end-1)*r.outRate - position; room > 0 {
		frames = (room + SampleRate - 1) / SampleRate
	}

	position += frames * SampleRate

	r.pos, r.frac = position/r.outRate, position%r.outRate
	if end > r.base {
		r.base = end // the history is already all zero: the caller checked
	}

	size := int(frames) * frameBytes
	if width == widthS32 {
		size *= s32Widen
	}

	clear(dst[:size])

	return dst[:size]
}
