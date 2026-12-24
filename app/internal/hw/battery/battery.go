// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package battery watches the SoundTouch Portable's battery pack and its charger, as stock's
// BatteryMonitor does (docs/hardware/portable/README.md).
//
// The pack is a smart battery at SMBus address 0x0b on the SCM's I2C0 (stock taigan_scm.dtb
// batmon@0b, no compatible: stock reads it from userspace over /dev/i2c-0). Words are little
// endian, without PEC. The charger has no interface of its own on the host: one GPIO says DC
// is present (gpio 27, low when it is) and one enables charging (gpio 104, active level in
// /mnt/nv/charger_active_level).
//
// The charge enable follows stock's rules: on with DC present until the pack says it is full,
// off when the pack reports a critical fault, cannot be read or is over-voltage. SHIP mode is
// a block write that cuts the speaker's power until DC comes back. It follows DC above 13 V,
// as on stock, and a pack that stays at 1 % on battery: stock ships that one from its deep
// sleep, which SoundTap does not have.
// Nothing here writes any other gauge register: not BatteryMode (0x03), not
// ManufacturerAccess (0x00), not PEC.
package battery

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// Gauge registers stock reads (SBS command codes, plus Bose's 0x36 fault code).
const (
	RegTemperature = 0x08 // 0.1 K
	RegVoltage     = 0x09 // mV
	RegCurrent     = 0x0a // mA, signed
	RegRSOC        = 0x0d // %
	RegStatus      = 0x16 // SBS BatteryStatus
	RegMfgName     = 0x20 // block: the pack's "personality"
	RegFault       = 0x36 // Bose: non-zero is a fault the pack reports

	// ShipCommand with ShipPayload is stock's SHIP request, a block write.
	ShipCommand = 0x30
)

// ShipPayload is the four bytes stock writes with ShipCommand.
const ShipPayload = "BOSE"

// BatteryStatus bits stock acts on.
const (
	statusFullyCharged = 0x20
	statusDischarging  = 0x40
	statusErrorMask    = 0x0f
)

// Thresholds from stock's BatteryMonitor.
const (
	overVoltageMV    = 13000 // with DC present, for overVoltageHold: ship
	overVoltageHold  = time.Second
	criticalRSOC     = 1  // % and below on battery: CriticallyDischarged
	criticalReadings = 10 // in a row before SHIP: one bad reading must not cut the power
	lowRSOC          = 20 // % and below on battery: the low-battery warning
	pollInterval     = time.Second
	readTries        = 4
	readRetryBackoff = 5 * time.Millisecond
	makerRetry       = 5 * time.Second
	unknownTries     = 5 // a wrong name may be a garbled one

	// wakePulse is how long stock turns the charger on before it first reads the pack: one
	// that shut itself off answers only then.
	wakePulse = 1400 * time.Millisecond
	// shipSettle is the wait before a SHIP is checked, and shipTries how often it is sent.
	shipSettle = 100 * time.Millisecond
	shipTries  = 10
)

// The pack makers stock knows.
const (
	makerICC   = "BOSE_ICC"
	makerSanyo = "BOSE_SANYO"
)

// The pack reports its temperature in tenths of a kelvin.
const (
	deciKelvinPerKelvin = 10
	kelvinAtZeroCelsius = 273.15
)

// Personalities are the pack makers stock knows; with any other name it does not monitor.
func Personalities() []string { return []string{makerICC, makerSanyo} }

// ErrUnknownPack says the pack's manufacturer name is none of Personalities.
var ErrUnknownPack = errors.New("battery: unknown pack")

// errNoMaker is a pack that answers without a name.
var errNoMaker = errors.New("battery: the pack gives no maker")

// Bus is the pack's SMBus, at address 0x0b.
type Bus interface {
	ReadWord(cmd byte) (uint16, error)
	ReadBlock(cmd byte) ([]byte, error)
	WriteBlock(cmd byte, data []byte) error
}

// Line is one GPIO line: Read for DC present, Write for the charge enable.
type Line interface {
	Read() (int, error)
	Write(v int) error
}

// Status is the pack as last read, for /api/health and the panel.
type Status struct {
	Present    bool    `json:"present"`
	Maker      string  `json:"maker,omitempty"`
	Level      int     `json:"level"`      // RSOC, %
	MilliVolts int     `json:"milliVolts"` // pack voltage
	MilliAmps  int     `json:"milliAmps"`  // positive charging, negative discharging
	Celsius    float64 `json:"celsius"`    // pack temperature
	OnDC       bool    `json:"onDC"`       // the charger is plugged in
	Charging   bool    `json:"charging"`   // the charge enable line is on
	Full       bool    `json:"full"`       // the pack says FullyCharged
	Low        bool    `json:"low"`        // on battery at or below 20 %
	Fault      uint16  `json:"fault"`      // the critical fault that stops charging, 0 for none
}

// Config wires a Monitor to its hardware.
type Config struct {
	Bus       Bus
	DCPresent Line // low while DC is present
	ChargeEn  Line
	// ChargeActiveHigh is the charge enable's active level (/mnt/nv/charger_active_level).
	ChargeActiveHigh bool
	// AllowShip lets the Monitor send the pack to SHIP mode as stock does; soundtapd always
	// sets it. Off (tests), it only logs.
	AllowShip bool
	Log       *slog.Logger
	// Now, Sleep and MakerRetry are for tests.
	Now        func() time.Time
	Sleep      func(time.Duration)
	MakerRetry time.Duration
}

// Monitor polls the pack once a second and applies stock's charge rules when allowed.
type Monitor struct {
	cfg       Config
	mu        sync.Mutex
	status    Status
	overSince time.Time
	flat      int    // readings in a row at criticalRSOC on battery
	lastCode  uint16 // the fault code last logged
	shipSent  int
	shipped   bool
}

// New is a Monitor for cfg. It takes cfg by value so that filling in the defaults never
// changes the caller's copy.
func New(cfg Config) *Monitor { //nolint:gocritic // hugeParam: a copy on purpose, and cmd/soundtapd uses New(cfg)
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}

	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if cfg.Sleep == nil {
		cfg.Sleep = time.Sleep
	}

	if cfg.MakerRetry == 0 {
		cfg.MakerRetry = makerRetry
	}

	// The rest starts at its zero value: no reading yet, nothing shipped.
	monitor := new(Monitor)
	monitor.cfg = cfg

	return monitor
}

// Status is the last reading.
func (m *Monitor) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.status
}

// Run polls until ctx ends. It returns ErrUnknownPack, as stock stops, when the pack names
// no known maker; the charge enable is left off then.
func (m *Monitor) Run(ctx context.Context) error {
	maker, err := m.findMaker(ctx)
	if err != nil || maker == "" {
		return err
	}

	m.cfg.Log.Info("battery pack", "maker", maker, "ship", m.cfg.AllowShip)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		m.Step(maker)

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// blockPayload is the data of an SMBus block read taken as plain bytes off the wire: the
// pack's count, then that many bytes. A count past what was read is cut to it.
func blockPayload(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}

	n := min(int(raw[0]), len(raw)-1)

	return append([]byte(nil), raw[1:1+n]...)
}

// Step reads the pack once and applies the rules. Exported for tests.
func (m *Monitor) Step(maker string) {
	reading := Status{
		Maker: maker,
	}

	dcLevel, dcErr := m.cfg.DCPresent.Read()
	if dcErr == nil {
		reading.OnDC = dcLevel == 0
	}

	var temp, volt, cur, rsoc, status, fault uint16

	err := errors.Join(
		m.word(RegTemperature, &temp), m.word(RegVoltage, &volt), m.word(RegCurrent, &cur),
		m.word(RegRSOC, &rsoc), m.word(RegStatus, &status))
	// Bose's fault code is a vendor register: a pack without it still reports its errors in
	// the status word, so a failed read is no fault code rather than no pack.
	if m.word(RegFault, &fault) != nil {
		fault = 0
	}

	if err != nil {
		// Stock turns the charger off when the pack cannot be read; it never charges blind.
		m.cfg.Log.Warn("battery: pack unreadable, charger off", "err", err)
		reading.Charging = m.charge(false)
		m.overSince, m.flat = time.Time{}, 0
		m.set(reading)

		return
	}

	reading.Present = true
	reading.Celsius = float64(temp)/deciKelvinPerKelvin - kelvinAtZeroCelsius
	reading.MilliVolts = int(volt)
	reading.MilliAmps = int(int16(cur))
	reading.Level = int(rsoc)
	reading.Full = status&statusFullyCharged != 0

	reading.Fault = criticalFault(maker, status, fault)
	if fault != m.lastCode {
		m.lastCode = fault
		m.cfg.Log.Warn("battery: pack fault code",
			"code", fmt.Sprintf("0x%04x", fault), "critical", reading.Fault != 0, "celsius", reading.Celsius)
	}

	reading.Low = !reading.OnDC && reading.Level <= lowRSOC
	m.countFlat(&reading, dcErr)
	m.apply(&reading)
	m.set(reading)
}

// findMaker reads the pack's maker, "" when ctx ended first. A read that fails is tried again;
// only a pack that keeps naming another maker is given up. The charger is off on return.
func (m *Monitor) findMaker(ctx context.Context) (string, error) {
	m.wake()

	onDC, unknown := m.onDC(), 0

	for {
		maker, err := m.maker()
		m.charge(false)

		if errors.Is(err, ErrUnknownPack) {
			unknown++
		}

		if err == nil || unknown == unknownTries {
			return maker, err
		}

		m.cfg.Log.Warn("battery: no answer from the pack yet", "err", err)

		select {
		case <-ctx.Done():
			return "", nil
		case <-time.After(m.cfg.MakerRetry):
		}

		// Again when the charger is plugged in, and only then: a pack that stays silent is
		// not charged blind.
		before := onDC

		onDC = m.onDC()
		if onDC && !before {
			m.wake()
		}
	}
}

// wake turns the charger on for as long as stock does before it first reads the pack.
func (m *Monitor) wake() {
	m.charge(true)
	m.cfg.Sleep(wakePulse)
}

// onDC reports whether the charger is plugged in; a line that cannot be read says no.
func (m *Monitor) onDC() bool {
	level, err := m.cfg.DCPresent.Read()

	return err == nil && level == 0
}

func (m *Monitor) maker() (string, error) {
	var raw []byte

	err := m.retry(func() error {
		var readErr error

		raw, readErr = m.cfg.Bus.ReadBlock(RegMfgName)
		if readErr != nil {
			return fmt.Errorf("battery: reading the maker: %w", readErr)
		}

		return nil
	})
	if err != nil {
		return "", err
	}

	name := strings.TrimRight(string(raw), "\x00 ")
	if name == "" {
		return "", errNoMaker
	}

	if slices.Contains(Personalities(), name) {
		return name, nil
	}

	return name, fmt.Errorf("%w %q", ErrUnknownPack, name)
}

// criticalFault is the fault stock stops charging for, 0 for none: an error bit in the status
// word, or a code the pack's maker uses for a critical fault. Bose's other codes (too hot or
// too cold, a flat pack that charges slowly at first) are reports, and charging goes on.
func criticalFault(maker string, status, code uint16) uint16 {
	if statusError := status & statusErrorMask; statusError != 0 {
		return cmp.Or(code, statusError)
	}

	const (
		highByte  = 0xff00 // the fault, of which the low byte gives details
		oneNibble = 0xf0f0 // the fault, where it is in the low byte
	)

	critical := false

	switch maker {
	case makerICC:
		const flag, notCritical7, temperature = 0x8000, 7, 8

		bare := code &^ flag
		critical = bare != 0 && bare != notCritical7 && bare != temperature
	case makerSanyo:
		critical = slices.Contains([]uint16{0x7000, 0x9000, 0xa000, 0xb000, 0xd000, 0xf000}, code&highByte) ||
			slices.Contains([]uint16{0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0xa0}, code&oneNibble)
	default:
		// Run stops at any other maker.
	}

	if critical {
		return code
	}

	return 0
}

// countFlat counts the readings in a row at criticalRSOC on battery. A reading whose DC line
// could not be read is none: the speaker may well be on DC.
func (m *Monitor) countFlat(reading *Status, dcErr error) {
	if dcErr == nil && !reading.OnDC && reading.Level <= criticalRSOC {
		m.flat++
	} else {
		m.flat = 0
	}
}

// apply is stock's charge rules for one reading, and SHIP. A fault only stops charging.
func (m *Monitor) apply(reading *Status) {
	now := m.cfg.Now()
	if !reading.OnDC || reading.MilliVolts <= overVoltageMV {
		// The one second is of over-voltage without a break: a reading from minutes ago
		// must not make the next single high reading ship the pack.
		m.overSince = time.Time{}
	}

	switch {
	case reading.Fault != 0:
		reading.Charging = m.charge(false)
	case reading.OnDC && reading.MilliVolts > overVoltageMV:
		reading.Charging = m.charge(false)
		if m.overSince.IsZero() {
			m.overSince = now
		} else if now.Sub(m.overSince) >= overVoltageHold {
			m.ship(fmt.Sprintf("%d mV with DC present", reading.MilliVolts))
		}
	case m.flat >= criticalReadings:
		reading.Charging = m.charge(false)
		m.ship(fmt.Sprintf("critically discharged at %d %%", reading.Level))
	default:
		reading.Charging = m.charge(reading.OnDC && !reading.Full)
	}
}

func (m *Monitor) set(s Status) {
	m.mu.Lock()
	m.status = s
	m.mu.Unlock()
}

func (m *Monitor) word(cmd byte, out *uint16) error {
	return m.retry(func() error {
		var readErr error

		*out, readErr = m.cfg.Bus.ReadWord(cmd)
		if readErr != nil {
			return fmt.Errorf("battery: reading 0x%02x: %w", cmd, readErr)
		}

		return nil
	})
}

// retry is stock's: up to four tries, 5 ms apart.
func (m *Monitor) retry(f func() error) error {
	var err error
	for range readTries {
		err = f()
		if err == nil {
			return nil
		}

		m.cfg.Sleep(readRetryBackoff)
	}

	return err
}

// charge drives the charge enable and reports whether charging is on.
func (m *Monitor) charge(enable bool) bool {
	if m.cfg.ChargeEn == nil {
		return false
	}

	level := 0

	lineHigh := enable == m.cfg.ChargeActiveHigh
	if lineHigh {
		level = 1
	}

	err := m.cfg.ChargeEn.Write(level)
	if err != nil {
		m.cfg.Log.Warn("battery: charge enable", "err", err)

		return false
	}

	return enable
}

// ship sends the pack to SHIP mode, with the charger off, when the owner allowed it. A pack
// that still answers afterwards did not take it and gets it again at the next reading, as on
// stock. Without permission it only logs what stock would have done.
func (m *Monitor) ship(why string) {
	if m.shipped || m.shipSent == shipTries {
		return
	}

	if !m.cfg.AllowShip {
		m.cfg.Log.Warn("battery: stock would ship the pack now; SHIP is not allowed", "why", why)

		return
	}

	m.cfg.Log.Warn("battery: shipping the pack", "why", why)

	m.shipSent++

	err := m.cfg.Bus.WriteBlock(ShipCommand, []byte(ShipPayload))
	if err != nil {
		m.cfg.Log.Error("battery: SHIP write", "err", err)

		return
	}

	m.cfg.Sleep(shipSettle)

	_, err = m.cfg.Bus.ReadWord(RegStatus)
	m.shipped = err != nil
}
