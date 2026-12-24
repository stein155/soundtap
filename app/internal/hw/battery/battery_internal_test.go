// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package battery

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"
	"time"
)

var (
	errNack            = errors.New("nack")
	errUnexpectedBlock = errors.New("unexpected block read")
	errGPIOGone        = errors.New("gpio gone")
)

type fakeBus struct {
	words  map[byte]uint16
	name   string
	fail   bool
	deaf   int // SHIP requests it ignores before it takes one and is gone
	writes [][]byte
}

func (b *fakeBus) ReadWord(cmd byte) (uint16, error) {
	if b.fail {
		return 0, errNack
	}

	return b.words[cmd], nil
}

func (b *fakeBus) ReadBlock(cmd byte) ([]byte, error) {
	if cmd != RegMfgName {
		return nil, errUnexpectedBlock
	}

	return []byte(b.name), nil
}

func (b *fakeBus) WriteBlock(cmd byte, data []byte) error {
	b.writes = append(b.writes, append([]byte{cmd}, data...))
	b.fail = len(b.writes) > b.deaf

	return nil
}

type fakeLine struct{ v, writes int }

func (l *fakeLine) Read() (int, error) { return l.v, nil }
func (l *fakeLine) Write(v int) error {
	l.v = v
	l.writes++

	return nil
}

func pack(volt, rsoc, status, fault uint16) *fakeBus {
	return &fakeBus{name: "BOSE_ICC", fail: false, deaf: 0, writes: nil, words: map[byte]uint16{
		RegTemperature: 2982, RegVoltage: volt, RegCurrent: 0xff9c, RegRSOC: rsoc,
		RegStatus: status, RegFault: fault,
	}}
}

// line is a GPIO line that reads level.
func line(level int) *fakeLine { return &fakeLine{v: level, writes: 0} }

func monitor(bus Bus, dcLine, enable *fakeLine, ship bool) *Monitor {
	return New(Config{
		Bus: bus, DCPresent: dcLine, ChargeEn: enable, ChargeActiveHigh: true, AllowShip: ship,
		Log: slog.New(slog.DiscardHandler), Now: nil, Sleep: func(time.Duration) {}, MakerRetry: time.Millisecond,
	})
}

func TestReadsThePack(t *testing.T) {
	t.Parallel()

	mon := monitor(pack(11800, 64, statusDischarging, 0), line(1), line(0), false)
	mon.Step("BOSE_ICC")

	status := mon.Status()
	if !status.Present || status.Level != 64 || status.MilliVolts != 11800 || status.MilliAmps != -100 ||
		status.OnDC {
		t.Fatalf("status %+v", status)
	}

	if status.Celsius < 25 || status.Celsius > 25.1 {
		t.Fatalf("temperature %.2f, want 25.05", status.Celsius)
	}
}

func TestWithoutShipPermissionTheGaugeIsNeverWritten(t *testing.T) {
	t.Parallel()

	bus, enable := pack(11800, 1, statusDischarging, 0x0101), line(1)
	mon := monitor(bus, line(0), enable, false)
	mon.Step("BOSE_ICC")

	if len(bus.writes) != 0 {
		t.Fatalf("wrote the gauge without permission: %v", bus.writes)
	}

	if enable.v != 0 {
		t.Fatal("charging with a pack fault")
	}
}

func TestChargesOnDCUntilFull(t *testing.T) {
	t.Parallel()

	enable := line(0)
	mon := monitor(pack(12100, 80, 0, 0), line(0), enable, true)
	mon.Step("BOSE_ICC")

	if !mon.Status().Charging || enable.v != 1 {
		t.Fatalf("not charging on DC: %+v line %d", mon.Status(), enable.v)
	}

	mon.cfg.Bus = pack(12600, 100, statusFullyCharged, 0)
	mon.Step("BOSE_ICC")

	if mon.Status().Charging || enable.v != 0 {
		t.Fatalf("still charging when full: line %d", enable.v)
	}
}

func TestActiveLowChargeEnable(t *testing.T) {
	t.Parallel()

	enable := line(1)
	mon := monitor(pack(12100, 80, 0, 0), line(0), enable, true)
	mon.cfg.ChargeActiveHigh = false
	mon.Step("BOSE_ICC")

	if enable.v != 0 {
		t.Fatalf("active-low enable written %d, want 0", enable.v)
	}
}

// The codes are stock's tests per maker (BatteryMonitor 0x2b518 and 0x2b644).
func TestOnlyACriticalFaultStopsChargingAndNoneShips(t *testing.T) {
	t.Parallel()

	critical := map[string]map[uint16]bool{
		makerICC: {0: false, 7: false, 8: false, 0x8000: false, 0x8008: false, 1: true, 0x42: true, 0x8001: true},
		makerSanyo: {
			0: false, 0x4000: false, 0x5000: false, 0x0100: false,
			0x0010: true, 0x00a0: true, 0x7000: true, 0x9001: true, 0xf000: true,
		},
	}
	for maker, codes := range critical {
		for code, stops := range codes {
			bus, enable := pack(12000, 50, 0, code), line(1)
			mon := monitor(bus, line(0), enable, true)
			mon.Step(maker)

			if charging := enable.v == 1; charging == stops || (mon.Status().Fault != 0) != stops {
				t.Errorf("%s code 0x%04x: charging %v, status %+v", maker, code, charging, mon.Status())
			}

			if len(bus.writes) != 0 {
				t.Errorf("%s code 0x%04x shipped the pack", maker, code)
			}
		}
	}
}

func TestAFlatPackOnBatteryShipsButNotOnDC(t *testing.T) {
	t.Parallel()

	bus := pack(10000, 1, statusDischarging, 0)
	dcLine := line(0)
	mon := monitor(bus, dcLine, line(0), true)

	for range criticalReadings {
		mon.Step(makerICC)
	}

	if len(bus.writes) != 0 {
		t.Fatal("shipped on DC")
	}

	dcLine.v = 1

	for range criticalReadings - 1 {
		mon.Step(makerICC)
	}

	bus.words[RegRSOC] = 40 // the readings before were wrong

	mon.Step(makerICC)

	bus.words[RegRSOC] = 1

	for range criticalReadings - 1 {
		mon.Step(makerICC)
	}

	if len(bus.writes) != 0 {
		t.Fatal("shipped before ten readings in a row")
	}

	mon.Step(makerICC)

	want := append([]byte{ShipCommand}, ShipPayload...)
	if len(bus.writes) != 1 || !bytes.Equal(bus.writes[0], want) {
		t.Fatalf("SHIP writes %v, want one %v", bus.writes, want)
	}
}

func TestSHIPIsSentAgainUntilThePackIsGone(t *testing.T) {
	t.Parallel()

	for deaf, want := range map[int]int{0: 1, 2: 3, 99: shipTries} {
		bus := pack(10000, 1, statusDischarging, 0)
		bus.deaf = deaf
		mon := monitor(bus, line(1), line(0), true)

		for range criticalReadings + 20 {
			mon.Step(makerICC)
		}

		if len(bus.writes) != want {
			t.Errorf("a pack deaf to %d requests got %d, want %d", deaf, len(bus.writes), want)
		}
	}
}

// sleeper is a pack that answers only after the charger was on, as one that shut itself off.
type sleeper struct {
	*fakeBus

	charger *fakeLine
	awake   bool
	reads   int
	garbled int // names it gets wrong once awake
}

func (b *sleeper) ReadBlock(cmd byte) ([]byte, error) {
	b.reads++

	b.awake = b.awake || b.charger.v == 1
	if !b.awake {
		return nil, errNack
	}

	if b.garbled > 0 {
		b.garbled--

		return []byte("BOSE_IC?"), nil
	}

	return b.fakeBus.ReadBlock(cmd)
}

func TestTheChargerWakesThePackBeforeItIsRead(t *testing.T) {
	t.Parallel()

	enable := line(0)
	bus := &sleeper{fakeBus: pack(12000, 50, 0, 0), charger: enable, awake: false, reads: 0, garbled: 3}
	mon := monitor(bus, line(0), enable, true)

	var slept []time.Duration

	mon.cfg.Sleep = func(d time.Duration) { slept = append(slept, d) }

	maker, err := mon.findMaker(t.Context())
	if err != nil || maker != makerICC {
		t.Fatalf("maker %q, %v: the pack was not woken", maker, err)
	}

	if len(slept) != 1 || slept[0] != wakePulse {
		t.Fatalf("waited %v with the charger on, want %v once", slept, wakePulse)
	}

	if bus.reads != 4 || enable.v != 0 {
		t.Fatalf("%d reads, charger line %d, want 4 and off", bus.reads, enable.v)
	}
}

func TestOverVoltageShipsAfterOneSecond(t *testing.T) {
	t.Parallel()

	bus := pack(13200, 90, 0, 0)
	now := time.Unix(0, 0)
	mon := monitor(bus, line(0), line(0), true)
	mon.cfg.Now = func() time.Time { return now }
	mon.Step("BOSE_ICC")

	if len(bus.writes) != 0 {
		t.Fatal("shipped at the first over-voltage reading")
	}

	now = now.Add(time.Second)

	mon.Step("BOSE_ICC")

	if len(bus.writes) != 1 {
		t.Fatal("did not ship after a second above 13 V")
	}
}

func TestUnreadablePackTurnsTheChargerOff(t *testing.T) {
	t.Parallel()

	bus, enable := pack(0, 0, 0, 0), line(1)
	bus.fail = true
	mon := monitor(bus, line(0), enable, true)
	mon.Step("BOSE_ICC")

	if enable.v != 0 || mon.Status().Present || len(bus.writes) != 0 {
		t.Fatalf("unreadable pack: line %d status %+v writes %v", enable.v, mon.Status(), bus.writes)
	}
}

func TestUnknownPackIsNotMonitored(t *testing.T) {
	t.Parallel()

	bus, enable := pack(12000, 50, 0, 0), line(1)
	bus.name = "ACME"

	mon := monitor(bus, line(0), enable, true)

	err := mon.Run(t.Context())
	if !errors.Is(err, ErrUnknownPack) {
		t.Fatalf("Run = %v, want ErrUnknownPack", err)
	}

	if enable.v != 0 {
		t.Fatal("charge enable left on for an unknown pack")
	}
}

// noFault is a pack without Bose's vendor fault register.
type noFault struct{ *fakeBus }

func (b noFault) ReadWord(cmd byte) (uint16, error) {
	if cmd == RegFault {
		return 0, errNack
	}

	return b.fakeBus.ReadWord(cmd)
}

func TestAPackWithoutTheFaultRegisterStillCharges(t *testing.T) {
	t.Parallel()

	enable := line(0)
	mon := monitor(noFault{pack(12000, 60, 0, 0)}, line(0), enable, false)
	mon.Step("BOSE_SANYO")

	if s := mon.Status(); !s.Present || !s.Charging || enable.v != 1 {
		t.Fatalf("status %+v, line %d", s, enable.v)
	}
}

func TestBlockPayload(t *testing.T) {
	t.Parallel()

	raw := append([]byte{10}, "BOSE_SANYO\xff\xff\xff"...)
	if got := string(blockPayload(raw)); got != "BOSE_SANYO" {
		t.Fatalf("payload = %q", got)
	}

	if got := blockPayload([]byte{0xff, 'a', 'b'}); string(got) != "ab" {
		t.Fatalf("a count past the read = %q", got)
	}

	if got := blockPayload(nil); got != nil {
		t.Fatalf("nothing read = %q", got)
	}
}

// The second above 13 V is one without a break: an over-voltage reading before the pack went
// silent, or before DC was pulled, does not make the next single one ship the pack.
func TestOverVoltageSecondStartsAgainAfterABreak(t *testing.T) {
	t.Parallel()

	bus, dcLine := pack(13200, 90, 0, 0), line(0)
	now := time.Unix(0, 0)
	mon := monitor(bus, dcLine, line(0), true)
	mon.cfg.Now = func() time.Time { return now }
	mon.Step("BOSE_ICC")

	bus.fail = true
	now = now.Add(time.Minute)

	mon.Step("BOSE_ICC")

	bus.fail = false
	now = now.Add(time.Minute)

	mon.Step("BOSE_ICC")

	dcLine.v = 1
	now = now.Add(time.Minute)

	mon.Step("BOSE_ICC")

	dcLine.v = 0
	now = now.Add(time.Minute)

	mon.Step("BOSE_ICC")

	if len(bus.writes) != 0 {
		t.Fatalf("shipped on single over-voltage readings minutes apart: %v", bus.writes)
	}

	now = now.Add(time.Second)

	mon.Step("BOSE_ICC")

	if len(bus.writes) != 1 {
		t.Fatal("did not ship after a second above 13 V")
	}
}

// An error bit in the status word stops charging but never ships.
func TestAStatusErrorAloneDoesNotShip(t *testing.T) {
	t.Parallel()

	bus, enable := pack(12000, 50, 0x0003, 0), line(1)
	mon := monitor(bus, line(0), enable, true)
	mon.Step("BOSE_ICC")

	if enable.v != 0 {
		t.Fatal("charging with an error in the status word")
	}

	if len(bus.writes) != 0 {
		t.Fatalf("shipped on a status error alone: %v", bus.writes)
	}
}

type brokenLine struct{}

func (brokenLine) Read() (int, error) { return 0, errGPIOGone }
func (brokenLine) Write(int) error    { return nil }

// A DC line that cannot be read says nothing about the power: low charge never ships then.
func TestAnUnreadableDCLineNeverShipsForLowCharge(t *testing.T) {
	t.Parallel()

	bus := pack(10000, 1, statusDischarging, 0)
	mon := New(Config{
		Bus: bus, DCPresent: brokenLine{}, ChargeEn: line(0), ChargeActiveHigh: false, AllowShip: true,
		Log: m0().cfg.Log, Now: m0().cfg.Now, Sleep: m0().cfg.Sleep, MakerRetry: 0,
	})
	mon.Step("BOSE_ICC")

	if len(bus.writes) != 0 {
		t.Fatal("shipped with the DC line unreadable")
	}
}

func m0() *Monitor { return monitor(pack(0, 0, 0, 0), line(0), line(0), true) }
