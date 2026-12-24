// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package abl

import (
	"log/slog"
	"testing"
	"time"
)

// wireByte is a byte on the wire and when its last bit is through.
type wireByte struct {
	value byte
	done  time.Duration
}

// uartLine is the bus in time, behind the speaker's UART: 19200 baud, and received bytes
// handed over 48 at a time or once the line was quiet for four byte times, as 8250_omap does.
type uartLine struct {
	host  *fakeHost
	clock time.Duration
	busy  time.Duration // when the wire is free again
	wire  []wireByte    // not yet handed over
	ready []byte        // handed over, not yet read
	gaps  []time.Duration
}

const (
	uartTrigger = 48
	uartTimeout = 4 * byteTime
)

func (l *uartLine) Write(data []byte) (int, error) {
	start := max(l.clock, l.busy)
	master := data[0] < 0x80

	if master {
		l.gaps = append(l.gaps, start-l.busy)
	}

	l.put(data, start)

	switch {
	case master:
		if answer := l.host.answer(data); len(answer) > 0 {
			l.put(answer, l.busy+ownSlot)
		}
	case data[0] == clientDatagram:
		l.host.heard(data)
	default:
		// No other frame has an answer.
	}

	return len(data), nil
}

func (l *uartLine) ReadByteWithin(wait time.Duration) (byte, error) {
	if len(l.ready) == 0 {
		if len(l.wire) == 0 {
			l.clock += wait

			return 0, ErrTimeout
		}

		given, count := l.handover()
		if given > l.clock+wait {
			l.clock += wait

			return 0, ErrTimeout
		}

		l.clock = max(l.clock, given)
		for _, b := range l.wire[:count] {
			l.ready = append(l.ready, b.value)
		}

		l.wire = l.wire[count:]
	}

	next := l.ready[0]
	l.ready = l.ready[1:]

	return next, nil
}

func (l *uartLine) put(data []byte, from time.Duration) {
	for _, b := range data {
		from += byteTime
		l.wire = append(l.wire, wireByte{value: b, done: from})
	}

	l.busy = from
}

// handover is when the UART gives its next bytes, and how many.
func (l *uartLine) handover() (time.Duration, int) {
	count := 1
	for count < len(l.wire) && count < uartTrigger && l.wire[count].done-l.wire[count-1].done <= uartTimeout+byteTime {
		count++
	}

	at := l.wire[count-1].done
	if count < uartTrigger {
		at += uartTimeout
	}

	return at, count
}

// uartRig is newRig over a uartLine, whose clock is the only one.
func uartRig(host *fakeHost) (*uartLine, *Session, *Master) {
	line := &uartLine{host: host, clock: 0, busy: 0, wire: nil, ready: nil, gaps: nil}
	epoch := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	master := NewMaster(line, nil)
	master.sleep = func(d time.Duration) { line.clock += d }
	master.now = func() time.Time { return epoch.Add(line.clock) }
	speaker := &fakeSpeaker{playing: false, volume: 30, set: nil, left: 0, muted: 0, hook: nil}
	session := NewSession(master, speaker, slog.New(slog.DiscardHandler))
	session.now = master.now

	return line, session, master
}

// The UART hands an echo over milliseconds after it was on the wire. The link has to work
// all the same, with silence before every master frame, also after a long datagram.
func TestTheLinkWorksBehindTheUARTsBuffer(t *testing.T) {
	t.Parallel()

	hosts := map[Host]*fakeHost{
		HostNelson: newFakeHost(3, ZoneHostLocal, 20, 0x30c0, 0),
		HostColin:  newFakeHost(3, ZoneHostLocal, 20, 0, 0x03),
		HostLuke:   newFakeHost(3, ZoneHostLocal, 20, 0, 0x11),
	}
	for want, host := range hosts {
		line, session, master := uartRig(host)
		for line.clock < 30*time.Second {
			session.Tick()

			err := master.Cycle()
			if err != nil {
				t.Fatalf("%v at %v: %v", want, line.clock, err)
			}
		}

		if got := session.Host(); got != want {
			t.Errorf("host %v, want %v", got, want)
		}

		for i, gap := range line.gaps[1:] {
			if gap < syncGap {
				t.Fatalf("%v: master frame %d after %v of silence, want %v", want, i+1, gap, syncGap)
			}
		}
	}
}

// Today's date in 150 ms steps does not fit 32 bits, which is what int has on the speaker.
func TestEverySilentRoomGetsItsTurnToday(t *testing.T) {
	t.Parallel()

	bus := newRig(nil)
	bus.now = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

	seen := map[int]bool{}
	for range roomCount {
		seen[bus.m.probeRoom()] = true
		bus.now = bus.now.Add(probeEvery)
	}

	for room := 1; room < roomCount; room++ {
		if !seen[room] {
			t.Errorf("room %d is never looked at", room)
		}
	}
}

func TestACollisionLosesNoFrame(t *testing.T) {
	t.Parallel()

	host := newFakeHost(1, ZoneAdapter, 20, 0x30c0, 0)
	bus := newRig(host)

	for bus.s.Host() == HostUnknown {
		bus.run(1)
	}

	bus.line.corrupt = true // the poll that carries the first registration message
	bus.run(200)

	sent := 0

	for _, frame := range bus.line.written {
		d, err := ParseP2PDatagram(frame)
		if err == nil && d.DstPort == PortRemote {
			sent++
		}
	}

	// The first one went out twice: only its poll's echo was bad.
	if want := len(RegistrationMessages(false)) + 1; sent != want {
		t.Fatalf("%d registration messages sent, want %d", sent, want)
	}
}

func TestTheSA4GetsTheVolumeAndMuteItIgnoredWhileTurningOn(t *testing.T) {
	t.Parallel()

	host := newFakeHost(1, ZoneOff, 0, 0, 0x03)
	bus := newRig(host)
	bus.run(400)

	before := len(commandsTo(host, CmdAttenuate))
	host.zone, host.vol = ZoneAdapter, 25 // on, at a level of its own

	bus.run(40)

	bus.sp.volume = 60
	bus.s.SetVolume(60)
	bus.s.SetMute(true)
	bus.run(480) // 7.8 s after it turned on

	host.vol = 100 - 60 // what it reports once it has the volume

	bus.run(120)

	sent := commandsTo(host, CmdAttenuate)[before:]
	if len(sent) != 3 || sent[1][2] != 100-60 || sent[2][2] != MuteUser {
		t.Fatalf("to the SA-4 after its 8 s: %x, want its volume, then the mute", sent)
	}

	if bus.sp.volume != 60 {
		t.Fatalf("the SA-4's own level %d replaced SoundTap's", bus.sp.volume)
	}
}

func TestTheHostsLevelIsTakenHoweverLateItIsKnown(t *testing.T) {
	t.Parallel()

	// Its status comes before its announcement.
	late := newFakeHost(4, ZoneAdapter, 45, 0x30c0, 0)
	bus := newRig(late)
	bus.s.poll(4, &PollReply{Zone: ZoneAdapter, Volume: 45, Muted: false})
	bus.run(600)

	if bus.sp.volume != 45 {
		t.Errorf("SoundTap at %d, want the Wave's 45", bus.sp.volume)
	}

	// Its knob turns right after SoundTap set a level.
	bus.s.SetVolume(30)

	late.vol = 30

	bus.run(10)

	late.vol = 52

	bus.run(200)

	if bus.sp.volume != 52 {
		t.Errorf("SoundTap at %d, want 52 from the knob", bus.sp.volume)
	}

	// Its level changes while it is muted.
	late.muted, late.vol = true, 20

	bus.run(200)

	late.muted = false

	bus.run(200)

	if bus.sp.volume != 20 {
		t.Errorf("SoundTap at %d, want 20 after the unmute", bus.sp.volume)
	}
}

func TestAHostThatIsOffHasNoLevel(t *testing.T) {
	t.Parallel()

	host := newFakeHost(1, ZoneOff, 0, 0, 0x11) // a Stereo JC reports attenuation: 0 is full
	bus := newRig(host)
	bus.run(600)

	if len(bus.sp.set) != 0 {
		t.Fatalf("levels taken from a host that is off: %v", bus.sp.set)
	}
}

func TestMuteFollowsBothWays(t *testing.T) {
	t.Parallel()

	host := newFakeHost(1, ZoneAdapter, 20, 0x30c0, 0)
	bus := newRig(nil)
	bus.s.SetMute(true) // before there is a host
	bus.line.host = host

	bus.run(400)

	if got := commandsTo(host, CmdAttenuate); len(got) != 1 || got[0][2] != MuteUser {
		t.Fatalf("a host found while SoundTap is muted got %x, want one mute", got)
	}

	host.muted = true

	bus.run(100)

	if bus.sp.muted != 0 {
		t.Fatal("the echo of SoundTap's own mute was taken as the host's")
	}

	host.muted = false // unmuted, then muted, on the host's own remote

	bus.run(100)

	if len(bus.sp.set) == 0 || bus.sp.set[len(bus.sp.set)-1] != 20 {
		t.Fatalf("the host's unmute did not reach SoundTap: %v", bus.sp.set)
	}

	host.muted = true

	bus.run(100)

	if bus.sp.muted != 1 {
		t.Fatalf("the host's mute reached SoundTap %d times, want once", bus.sp.muted)
	}

	if got := commandsTo(host, CmdAttenuate); len(got) != 1 {
		t.Fatalf("the host's own mutes went back to it: %x", got)
	}
}
