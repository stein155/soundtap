// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/btctl"
	"github.com/stein155/soundtap/app/internal/btstandby"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

const testGrace = 300 * time.Millisecond

type standbyRig struct {
	fake    *fakeBlueZ
	agent   *Agent
	speaker *speakerstate.Speaker
	left    chan struct{}
}

func newStandbyRig(t *testing.T, source string) *standbyRig {
	t.Helper()

	return newStandbyRigWith(t, source, func(*standbyRig, *Hooks) {})
}

// newStandbyRigWith is newStandbyRig with more hooks, which more sets on the rig.
func newStandbyRigWith(t *testing.T, source string, more func(*standbyRig, *Hooks)) *standbyRig {
	t.Helper()
	fake := twoPhones(t)
	ctx := t.Context()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, source)
	if err != nil {
		t.Fatal(err)
	}

	bus := func(ctx context.Context) (*sysbus.Conn, error) {
		return sysbus.Dial(ctx, fake.bus.Addr, time.Second)
	}
	hook := btstandby.WhenPhoneLeft(ctx, speaker, func() (bool, bool) {
		return btctl.AudioConnected(ctx, bus, nil)
	}, func() bool { return false }, testGrace, slog.Default())
	left := make(chan struct{}, 10)
	rig := &standbyRig{fake: fake, agent: nil, speaker: speaker, left: left}
	hooks := noHooks()
	hooks.PhoneLeft = func(back <-chan struct{}) func() {
		run := hook(back)

		left <- struct{}{}

		return run
	}
	more(rig, &hooks)
	rig.agent, _, _ = startWith(t, fake, hooks)
	rig.connect(t, phoneA)

	return rig
}

func (r *standbyRig) connect(t *testing.T, path dbus.ObjectPath) {
	t.Helper()
	r.fake.connect(path)
	waitFor(t, func() bool {
		r.agent.mu.Lock()
		defer r.agent.mu.Unlock()

		return r.agent.audioDevices[path]
	})
}

// notYet fails the test with why when the speaker is in standby before testGrace has passed
// since from, taken before the departure whose grace runs: the grace cannot end sooner. A
// runner that stalled until past the grace cannot tell a standby that came early from one
// that is due, and only logs it.
func (r *standbyRig) notYet(t *testing.T, from time.Time, why string) {
	t.Helper()

	if !r.speaker.IsStandby() {
		return
	}

	if took := time.Since(from); took < testGrace {
		t.Fatal(why)
	} else {
		t.Logf("standby %v after the departure, past the grace: too late to tell", took)
	}
}

func (r *standbyRig) depart(t *testing.T, path dbus.ObjectPath) {
	t.Helper()
	r.fake.mu.Lock()
	r.fake.connected[path] = false
	r.fake.audio[path] = false
	r.fake.mu.Unlock()
	r.fake.emit(path, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Connected": dbus.MakeVariant(false)}, []string{})

	select {
	case <-r.left:
	case <-time.After(5 * time.Second):
		t.Fatal("disconnect not handled")
	}
}

func (r *standbyRig) standby(t *testing.T) {
	t.Helper()
	waitFor(t, r.speaker.IsStandby)
}

func TestPhoneDepartureStandbyIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	from := time.Now()

	rig.depart(t, phoneA)
	time.Sleep(testGrace / 3)
	rig.notYet(t, from, "standby before grace")

	rig.standby(t)
}

func TestPhoneDepartureSourceSelectionIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.depart(t, phoneA)
	_ = rig.speaker.SetSource(t.Context(), "AUX")
	_ = rig.speaker.SetSource(t.Context(), "BLUETOOTH")

	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("old timer ended new Bluetooth selection")
	}
}

func TestDepartureOnOtherSourceIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "AUX")
	rig.depart(t, phoneA)
	_ = rig.speaker.SetSource(t.Context(), "BLUETOOTH")

	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("departure on AUX ended a later Bluetooth selection")
	}
}

func TestUnrelatedLinkDoesNotCancelStandbyIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.depart(t, phoneA)
	rig.fake.link(phoneB)
	rig.fake.link("/org/bluez/hci1/dev_Z")
	rig.standby(t)
}

func TestRetryFailedLookupIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.depart(t, phoneA)
	rig.fake.mu.Lock()
	rig.fake.failObjects = 1
	rig.fake.mu.Unlock()
	rig.standby(t)
}

func TestReconnectCancelsStandbyIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.depart(t, phoneA)
	rig.fake.link(phoneA)
	waitFor(t, func() bool {
		rig.agent.mu.Lock()
		defer rig.agent.mu.Unlock()

		return rig.agent.audioDevices[phoneA]
	})
	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("standby after reconnection")
	}
}

func TestUnpairStandbyIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.fake.mu.Lock()
	rig.fake.connected[phoneA] = false
	rig.fake.audio[phoneA] = false
	rig.fake.mu.Unlock()
	rig.fake.emit("/", objectManagerIface+".InterfacesRemoved", phoneA, []string{deviceIface})
	rig.standby(t)
}

func TestTakeoverKeepsSpeakerOnIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.connect(t, phoneB)
	waitFor(t, func() bool { return slices.Contains(rig.fake.takeDropped(), phoneA) })
	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("standby during takeover")
	}

	if n := len(rig.left); n != 0 {
		t.Fatalf("the takeover's own disconnect ran the departure hook %d times", n)
	}

	rig.depart(t, phoneB)
	rig.standby(t)
}

func TestUnrelatedDepartureDoesNotShortenGraceIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.fake.link(phoneB)
	rig.fake.drop(phoneB)
	time.Sleep(2 * testGrace / 3)

	if n := len(rig.left); n != 0 {
		t.Fatalf("an unrelated departure ran the departure hook %d times", n)
	}

	from := time.Now()

	rig.depart(t, phoneA)
	time.Sleep(testGrace / 2)
	rig.notYet(t, from, "an unrelated departure shortened the phone grace")

	rig.standby(t)
}

func TestFailedTakeoverDoesNotSuppressLaterDepartureIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.fake.mu.Lock()
	rig.fake.failDisconnect = true
	rig.fake.mu.Unlock()
	rig.connect(t, phoneB)
	waitFor(t, func() bool {
		rig.agent.mu.Lock()
		defer rig.agent.mu.Unlock()

		_, marked := rig.agent.takenOver[phoneA]

		return !marked
	})
	rig.depart(t, phoneB)
	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("standby while the first phone still has audio")
	}

	rig.depart(t, phoneA)
	rig.standby(t)
}

func TestLinkLossStandbyIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	rig.fake.mu.Lock()
	rig.fake.dropReason = reasonTimeout
	rig.fake.mu.Unlock()
	rig.fake.drop(phoneA)

	select {
	case <-rig.left:
	case <-time.After(5 * time.Second):
		t.Fatal("link loss did not start standby")
	}

	rig.standby(t)
}

func TestReconnectThenDepartureStartsNewGraceIntegration(t *testing.T) {
	t.Parallel()
	rig := newStandbyRig(t, "BLUETOOTH")
	first := time.Now()

	rig.depart(t, phoneA)
	time.Sleep(testGrace / 2)
	rig.connect(t, phoneA)

	from := time.Now()

	rig.depart(t, phoneA)
	time.Sleep(2 * testGrace / 3)

	if from.Sub(first) < testGrace {
		rig.notYet(t, from, "an earlier departure shortened the second grace")
	} else {
		t.Logf("back %v after the first departure, past its grace: too late to tell", from.Sub(first))
	}

	rig.standby(t)
}

// Either recently departed audio phone can return while the other phone's grace is running.
func TestEarlierPhoneReconnectCancelsLatestGraceIntegration(t *testing.T) {
	t.Parallel()

	rig := newStandbyRig(t, "BLUETOOTH")
	rig.fake.mu.Lock()
	rig.fake.failDisconnect = true
	rig.fake.mu.Unlock()
	rig.connect(t, phoneB)
	rig.depart(t, phoneA)
	rig.depart(t, phoneB)
	rig.fake.link(phoneA)
	waitFor(t, func() bool {
		rig.agent.mu.Lock()
		defer rig.agent.mu.Unlock()

		return rig.agent.audioDevices[phoneA]
	})

	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("an earlier phone's reconnect did not cancel the latest grace")
	}
}

// A bare link from an earlier session does not cancel a later phone's grace.
func TestOldPhoneBareLinkDoesNotCancelNewSessionIntegration(t *testing.T) {
	t.Parallel()

	rig := newStandbyRig(t, "BLUETOOTH")
	rig.depart(t, phoneA)
	rig.standby(t)
	_ = rig.speaker.SetSource(t.Context(), "BLUETOOTH")
	rig.connect(t, phoneB)
	rig.depart(t, phoneB)
	rig.fake.link(phoneA)
	rig.standby(t)
}

// A transport whose device lookup fails still belongs to its phone: when that phone
// leaves, the speaker goes to standby.
func TestFailedTransportLookupKeepsStandbyIntegration(t *testing.T) {
	t.Parallel()

	rig := newStandbyRig(t, "BLUETOOTH")
	rig.depart(t, phoneA)
	rig.fake.mu.Lock()
	rig.fake.failObjects = 1
	rig.fake.mu.Unlock()
	rig.fake.connect(phoneB)
	waitFor(t, func() bool {
		rig.fake.mu.Lock()
		defer rig.fake.mu.Unlock()

		return rig.fake.failObjects == 0
	})
	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("standby while the new phone plays")
	}

	rig.depart(t, phoneB)
	rig.standby(t)
}

// Pairing selects Bluetooth; a phone that pairs and leaves before its audio starts ends it.
func TestPairedPhoneLeavesBeforeAudioIntegration(t *testing.T) {
	t.Parallel()

	const newPhone = adapterPath + "/dev_C"

	rig := newStandbyRig(t, "BLUETOOTH")
	rig.depart(t, phoneA)
	rig.standby(t)
	_ = rig.speaker.SetSource(t.Context(), "BLUETOOTH")

	err := rig.agent.Pair(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	rig.fake.link(newPhone)
	rig.fake.emit(newPhone, propsIface+".PropertiesChanged", deviceIface,
		map[string]dbus.Variant{"Paired": dbus.MakeVariant(true)}, []string{})
	waitFor(t, func() bool {
		rig.agent.mu.Lock()
		defer rig.agent.mu.Unlock()

		return rig.agent.audioDevices[newPhone]
	})
	rig.depart(t, newPhone)
	rig.standby(t)
}

// A local pause waits for its own phone's acknowledgment; a phone that takes over before
// it starts ungated and plays at once, whether its transport or
// its first AVRCP status comes first.
func TestHandoffStartsUngatedIntegration(t *testing.T) {
	t.Parallel()

	for name, arrive := range map[string]func(*testing.T, *standbyRig){
		"transport first": func(t *testing.T, rig *standbyRig) { t.Helper(); rig.connect(t, phoneB) },
		"status first":    func(_ *testing.T, rig *standbyRig) { rig.fake.link(phoneB) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			handoffAfterLocalPause(t, arrive)
		})
	}
}

func handoffAfterLocalPause(t *testing.T, arrive func(*testing.T, *standbyRig)) {
	t.Helper()

	statuses := make(chan string, 10)
	rig := newStandbyRigWith(t, "BLUETOOTH", func(rig *standbyRig, hooks *Hooks) {
		hooks.WantTrack, hooks.SetTrack = func() bool { return true }, func(string, Track) {}
		hooks.PlayerStatus = func(status string) {
			rig.speaker.BluetoothStatusChanged(status)

			statuses <- status
		}
		hooks.PhoneChanged = rig.speaker.BluetoothPhoneChanged
	})

	status := func(phone dbus.ObjectPath, value string) {
		t.Helper()
		rig.fake.emit(phone+"/player0", propsIface+".PropertiesChanged", playerIface,
			map[string]dbus.Variant{"Status": dbus.MakeVariant(value)}, []string{})

		select {
		case <-statuses:
		case <-time.After(5 * time.Second):
			t.Fatal("status not delivered")
		}
	}
	playStatus := func() string { return rig.speaker.StatusSnapshot().PlayStatus }

	status(phoneA, "stopped")
	rig.speaker.ApplyKey("PAUSE")
	// The guard holds against the paused phone's own queued playing.
	status(phoneA, "playing")

	if got := playStatus(); got != "PAUSE_STATE" {
		t.Fatalf("stale playing from the paused phone: %s", got)
	}

	rig.depart(t, phoneA)

	arrive(t, rig)
	status(phoneB, "playing")

	if got := playStatus(); got != "PLAY_STATE" {
		t.Fatalf("the new phone stayed gated by the old phone's pause: %s", got)
	}
}

// A paired phone whose trust write failed still owns the audio it streams, though it
// evicts nobody.
func TestUntrustedPhoneOwnsAudioIntegration(t *testing.T) {
	t.Parallel()

	rig := newStandbyRig(t, "BLUETOOTH")
	rig.connect(t, untrusted)

	if got := rig.fake.takeDropped(); len(got) != 0 {
		t.Fatalf("an untrusted phone disconnected %v", got)
	}

	rig.depart(t, phoneA)
	time.Sleep(2 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("standby while the untrusted phone streams")
	}

	rig.depart(t, untrusted)
	rig.standby(t)
}

// While BlueZ cannot say whether a phone is back, the grace does not end in standby.
func TestUnknownLookupDoesNotStandbyIntegration(t *testing.T) {
	t.Parallel()

	rig := newStandbyRig(t, "BLUETOOTH")
	rig.fake.mu.Lock()
	rig.fake.failObjects = 1 << 20
	rig.fake.mu.Unlock()
	rig.depart(t, phoneA)
	time.Sleep(3 * testGrace)

	if rig.speaker.IsStandby() {
		t.Fatal("standby on an unanswered lookup")
	}

	rig.fake.mu.Lock()
	rig.fake.failObjects = 0
	rig.fake.mu.Unlock()
	rig.standby(t)
}

// A phone that a takeover disconnected and that comes back is a phone again: its later
// departure, within the takeover's window, ends Bluetooth.
func TestTakenOverPhoneReturnsIntegration(t *testing.T) {
	t.Parallel()

	rig := newStandbyRig(t, "BLUETOOTH")
	rig.connect(t, phoneB)
	waitFor(t, func() bool { return slices.Contains(rig.fake.takeDropped(), phoneA) })
	rig.connect(t, phoneA)
	waitFor(t, func() bool { return slices.Contains(rig.fake.takeDropped(), phoneB) })
	rig.depart(t, phoneA)
	rig.standby(t)
}
