// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"
)

// DCOffset watches the amplifier outputs for DC, as stock scmmond does when Shepherd starts
// it with --dc-offset (spotty, mojo and taigan; not rhino, burns or lisa). Two ADC channels,
// paoffset1 and paoffset2 (AM335x AIN2 and AIN3), sense the two outputs; stock filters each
// with a 64-tap low-pass FIR and, when the filtered readings differ by more than its limit,
// logs "DC Offset exceeds limit, shutting down amps", puts the amplifier in standby and keeps
// it there until reboot. A DC fault drives the voice coils until they overheat.
//
// Here the trip only logs and warns until dcOffsetLimit is calibrated (dcOffsetEnforce).
type DCOffset struct {
	enabled bool          // the model runs the check (model.Model.DCOffset)
	enforce bool          // over the limit parks the amplifier; otherwise it only warns
	root    string        // the IIO device tree; tests point it at a fake one
	every   time.Duration // poll interval; tests reduce it
	tripped atomic.Bool
	pa1     movingAverage // belong to Run's goroutine
	pa2     movingAverage
}

// DCOffsetHooks are what the watch asks soundtapd and tells it.
type DCOffsetHooks struct {
	Powered func() bool       // whether the amplifier's power line is on
	Trip    func()            // park the amplifier; called once, only when enforcing
	Warn    func(text string) // a health warning
}

// NewDCOffset is the watch of a model that runs it when enabled.
func NewDCOffset(enabled bool) *DCOffset {
	var empty movingAverage

	return &DCOffset{
		enabled: enabled, enforce: dcOffsetEnforce, root: iioRoot, every: dcOffsetPoll,
		pa1: empty, pa2: empty,
	}
}

const (
	// iioRoot is the IIO device tree.
	iioRoot = "/sys/bus/iio/devices"
	// am335xADCName starts the name of the AM335x ADC's IIO device: the mainline driver names
	// it after its platform device, "TI-am335x-adc.0.auto".
	am335xADCName = "TI-am335x-adc"
	// The paoffset channels, as stock's device trees number them (paoffset1@2, paoffset2@3).
	paOffset1Raw = "in_voltage2_raw"
	paOffset2Raw = "in_voltage3_raw"
	// dcOffsetPoll is how often both channels are read: dcOffsetTaps reads fill the filter
	// in 3.2 s.
	dcOffsetPoll = 100 * time.Millisecond
	// dcOffsetTaps is the moving average's length. A single full-scale spike (4095 counts)
	// moves the average by at most 128, half the limit, so one bad sample cannot trip it.
	dcOffsetTaps = 32
	// dcOffsetLimit is the largest filtered difference between the two channels, in ADC
	// counts, before the amplifier is shut down. 251 is stock scmmond's value on its own scale:
	// its FIR coefficients sum to about 1.163 and its driver is Bose's, not this IIO one, so
	// it is not known to be 251 raw counts here.
	//
	// ponytail: uncalibrated. Read in_voltage2_raw and in_voltage3_raw on a healthy unit of
	// each model, idle and at full volume (the "dcoffset" log lines carry the filtered
	// readings and the largest difference), and set the limit from the spread seen.
	dcOffsetLimit = 251
	// dcOffsetEnforce makes the watch park the amplifier over the limit. Off until the limit
	// is calibrated: a healthy unit read wrong would go silent at every boot.
	//
	// ponytail: log-only. Turn on once dcOffsetLimit is set from hand readings, with stock's
	// adcbias line (gpio1_13 on the SCM, gpio1_15 on the SM2) driven if the readings need it.
	dcOffsetEnforce = false
	// dcOffsetEdgeReads is how many reads after an amplifier power edge stay out of the
	// filter (5 s): the edge's transient is logged on its own, and the filter starts afresh.
	dcOffsetEdgeReads = 50
	// dcOffsetStatsReads is how often the filtered readings are logged: every 5 minutes,
	// with the largest difference since the last line, for calibration from support bundles.
	dcOffsetStatsReads = 3000
	// dcOffsetReadFailLimit is how many failed reads in a row end the watch, as the amp
	// fault watch does, rather than warn forever into a RAM-backed log.
	dcOffsetReadFailLimit = 5
)

// errNoADC is a board whose kernel shows no AM335x ADC with both paoffset channels.
var errNoADC = errors.New("no AM335x ADC with the paoffset channels")

// movingAverage is the mean of the last dcOffsetTaps samples.
type movingAverage struct {
	buf     [dcOffsetTaps]int
	n, next int
	sum     int
}

// add takes one sample and returns the mean, and whether the window is full yet.
func (m *movingAverage) add(v int) (int, bool) {
	m.sum += v - m.buf[m.next]
	m.buf[m.next] = v
	m.next = (m.next + 1) % dcOffsetTaps

	if m.n < dcOffsetTaps {
		m.n++
	}

	return m.sum / m.n, m.n == dcOffsetTaps
}

// Tripped reports whether a DC offset shut the amplifier down; it stays set until reboot.
func (d *DCOffset) Tripped() bool { return d.tripped.Load() }

// Run reads both channels every poll until ctx ends. When the filtered readings differ by
// more than dcOffsetLimit and the watch enforces, it latches, calls hooks.Trip once and
// stops: only a reboot clears it. Otherwise it logs and warns once and keeps watching.
// The reads in the dcOffsetEdgeReads after an amplifier power edge stay out of the filter.
// A model that does not run the check returns at once; a watch that cannot run says so
// through hooks.Warn. Call in a goroutine.
func (d *DCOffset) Run(ctx context.Context, hooks DCOffsetHooks, log *slog.Logger) {
	if !d.enabled {
		return
	}

	dev, err := findADC(d.root)
	if err != nil {
		log.Error("dcoffset: no ADC; DC offset watch off", "err", err)
		hooks.Warn("DC offset watch off: the amplifier output ADC is missing")

		return
	}

	log.Info("dcoffset: watching the amplifier outputs", "device", dev, "limit", dcOffsetLimit,
		"enforce", d.enforce)

	state := dcWatch{powered: hooks.Powered()}

	err = d.poll(ctx, &state, dev, hooks, log)
	if err != nil {
		log.Error("dcoffset: DC offset watch off after repeated read failures",
			"attempts", dcOffsetReadFailLimit, "err", err)
		hooks.Warn("DC offset watch off: the amplifier output ADC is unreadable")
	}
}

// poll judges a reading of both channels of the ADC at dev every d.every until the watch
// trips or ctx ends. The channels stay open between reads. An open or a read that fails
// counts towards dcOffsetReadFailLimit, and the next poll opens both afresh, as each read
// did when it opened its own file.
func (d *DCOffset) poll(ctx context.Context, state *dcWatch, dev string, hooks DCOffsetHooks, log *slog.Logger) error {
	var ch1, ch2 *rawFile

	drop := func() {
		ch1.close()
		ch2.close()

		ch1, ch2 = nil, nil
	}
	defer drop()

	return pollEvery(ctx, d.every, dcOffsetReadFailLimit, func() (bool, error) {
		if ch1 == nil {
			var err1, err2 error

			ch1, err1 = openRaw(filepath.Join(dev, paOffset1Raw))
			ch2, err2 = openRaw(filepath.Join(dev, paOffset2Raw))

			openErr := errors.Join(err1, err2)
			if openErr != nil {
				drop()

				return false, openErr
			}
		}

		pa1, err1 := ch1.read()
		pa2, err2 := ch2.read()

		readErr := errors.Join(err1, err2)
		if readErr != nil {
			drop()

			return false, readErr
		}

		return d.judge(state, pa1, pa2, hooks, log), nil
	}, func(error) {})
}

// dcWatch is Run's state between reads.
type dcWatch struct {
	powered                           bool // the amplifier's power line at the last read
	reads, settle, edgeMax, periodMax int  // reads judged; reads left after an edge; largest diffs
	warned                            bool // the log-only warning was given
}

// judge takes one reading of both channels and reports whether the watch tripped and ends.
func (d *DCOffset) judge(state *dcWatch, pa1, pa2 int, hooks DCOffsetHooks, log *slog.Logger) bool {
	if now := hooks.Powered(); now != state.powered {
		state.powered, state.settle, state.edgeMax = now, dcOffsetEdgeReads, 0
	}

	if state.settle > 0 {
		state.edgeMax = max(state.edgeMax, absInt(pa1-pa2))

		state.settle--
		if state.settle == 0 {
			log.Info("dcoffset: after an amplifier power edge", "on", state.powered, "max_raw_diff", state.edgeMax)
			d.restart()
		}

		return false
	}

	avg1, avg2, over := d.fold(pa1, pa2)
	if d.pa1.n == dcOffsetTaps { // a filling window, after boot or an edge, is not a reading
		state.periodMax = max(state.periodMax, absInt(avg1-avg2))
	}

	state.reads++
	if state.reads%dcOffsetStatsReads == 0 {
		log.Info("dcoffset", "pa1", avg1, "pa2", avg2, "max", state.periodMax, "limit", dcOffsetLimit,
			"powered", state.powered)

		state.periodMax = 0
	}

	switch {
	case !over, state.warned:
		return false
	case d.enforce:
		d.tripped.Store(true)
		log.Error("DC offset exceeds limit, shutting down amps", "pa1", avg1, "pa2", avg2, "limit", dcOffsetLimit)
		hooks.Trip()

		return true
	default:
		state.warned = true

		log.Error("DC offset exceeds limit; logging only until calibrated",
			"pa1", avg1, "pa2", avg2, "limit", dcOffsetLimit, "powered", state.powered)
		hooks.Warn("DC offset over the limit on the amplifier outputs (logging only until calibrated)")

		return false
	}
}

// restart empties the filter: it judges again once it is full of fresh reads.
func (d *DCOffset) restart() {
	var empty movingAverage

	d.pa1, d.pa2 = empty, empty
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}

	return v
}

// fold filters one reading of each channel and returns the filtered values and whether
// they differ by more than the limit. An unfilled window never trips: it is still settling.
func (d *DCOffset) fold(pa1, pa2 int) (int, int, bool) {
	avg1, full := d.pa1.add(pa1)
	avg2, _ := d.pa2.add(pa2)

	return avg1, avg2, full && absInt(avg1-avg2) > dcOffsetLimit
}

// findADC is the directory of the AM335x ADC's IIO device under root, by its name, with
// both paoffset channels.
func findADC(root string) (string, error) {
	names, _ := filepath.Glob(filepath.Join(root, "iio:device*", "name"))
	for _, name := range names {
		raw, err := os.ReadFile(name)
		if err != nil || !bytes.HasPrefix(raw, []byte(am335xADCName)) {
			continue
		}

		dev := filepath.Dir(name)
		_, err1 := os.Stat(filepath.Join(dev, paOffset1Raw))

		_, err2 := os.Stat(filepath.Join(dev, paOffset2Raw))
		if err1 == nil && err2 == nil {
			return dev, nil
		}
	}

	return "", fmt.Errorf("%w under %s", errNoADC, root)
}

// rawFile is one IIO raw value, open for as long as the watch runs. Opening and closing both
// channels ten times a second was up to 8 % of soundtapd's processor on an ST20 leading a group
// (2027-01-02); a read at offset 0 of the open file makes the driver convert afresh.
type rawFile struct {
	file *os.File
	buf  [rawValueBytes]byte
}

// rawValueBytes holds any value a 12-bit ADC reports, with its newline.
const rawValueBytes = 16

// openRaw opens one IIO raw value for reading again and again.
func openRaw(path string) (*rawFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	return &rawFile{file: file}, nil
}

// read reads the value now.
func (r *rawFile) read() (int, error) {
	n, err := r.file.ReadAt(r.buf[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, fmt.Errorf("read %s: %w", r.file.Name(), err)
	}

	v, err := strconv.Atoi(string(bytes.TrimSpace(r.buf[:n])))
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", r.file.Name(), err)
	}

	return v, nil
}

// close closes the file; a nil rawFile, one that never opened, is fine.
func (r *rawFile) close() {
	if r != nil {
		_ = r.file.Close()
	}
}
