// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package identity

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stein155/soundtap/app/internal/hw/model"
)

func TestIdentityDefaultsAreModelSpecific(t *testing.T) {
	t.Setenv("SOUNDTAP_DEFAULT_NAME", "")
	t.Setenv("SOUNDTAP_DEVICE_ID", "")
	netDir := withNetDir(t, nil)

	name, id := Defaults(new(model.Named(model.ST20)), netDir)
	// No MAC to read here, so the name is what is left of the label: what it runs and
	// which model. The id keeps its own fallback, which is per model too.
	if name != "SoundTap ST20" || id != "SOUNDTAPST20" {
		t.Fatalf("ST20 defaults = %q, %q", name, id)
	}
}

// withNetDir is a temporary /sys/class/net holding the given interfaces, so a test is not
// answered by whatever host it runs on.
func withNetDir(t *testing.T, ifaces map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	for name, mac := range ifaces {
		err := os.MkdirAll(filepath.Join(dir, name), 0o755)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(filepath.Join(dir, name, "address"), []byte(mac+"\n"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

// Two speakers of one model used to answer to the same device id, which every
// persistent multi-device relation would then key off.
func TestDeviceIDComesFromTheMACWhenTheEnvironmentIsAbsent(t *testing.T) {
	t.Setenv("SOUNDTAP_DEVICE_ID", "")
	netDir := withNetDir(t, map[string]string{"wlan0": "02:00:00:a1:b2:30", "eth0": "00:00:00:00:00:00"})

	if _, id := Defaults(new(model.Named(model.ST10)), netDir); id != "020000A1B230" {
		t.Errorf("ST10 device id = %q, want the wlan0 MAC", id)
	}
	// The ST20 reads its wired port first, as init.d/soundtap does.
	netDir = withNetDir(t, map[string]string{"wlan0": "02:00:00:a1:b2:30", "eth0": "02:11:22:33:44:55"})

	if _, id := Defaults(new(model.Named(model.ST20)), netDir); id != "021122334455" {
		t.Errorf("ST20 device id = %q, want the eth0 MAC", id)
	}
	// An interface whose firmware has not loaded reports all zeroes; it is not an
	// identity, and the model fallback is better than a shared one.
	netDir = withNetDir(t, map[string]string{"wlan0": "00:00:00:00:00:00"})

	if _, id := Defaults(new(model.Named(model.ST10)), netDir); id != "SOUNDTAPST10" {
		t.Errorf("all-zero MAC gave device id %q", id)
	}
}

func TestST20MigratesOnlyWrongDefaultName(t *testing.T) {
	t.Parallel()

	st20 := model.Named(model.ST20)

	if !shouldInitializeName(&st20, "Bose ST10 (SoundTap)", "") {
		t.Fatal("ST20 legacy default was not migrated")
	}

	if shouldInitializeName(&st20, "Living Room", "") {
		t.Fatal("custom ST20 name would be overwritten")
	}
}

func TestManufacturingSerialIsPackagedProduct(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	proc := filepath.Join(dir, "mtd")

	err := os.WriteFile(proc, []byte(`mtd7: 00040000 00020000 "NAND.Manufacturing-Data"`+"\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	data := make([]byte, packagedSerialOffset+serialFieldSize)
	binary.LittleEndian.PutUint16(data[0:2], 0xb05e)
	binary.LittleEndian.PutUint16(data[2:4], 2)
	binary.LittleEndian.PutUint16(data[4:6], 0x384)
	copy(data[0x1c0:], "SCM-NEIGHBOUR")
	copy(data[packagedSerialOffset:], "SERIAL0000000010A")

	err = os.WriteFile(filepath.Join(dir, "mtd7"), data, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	got, err := readManufacturingSerial(proc, dir)
	if err != nil || got != "SERIAL0000000010A" {
		t.Fatalf("serial = %q, %v", got, err)
	}
}

func TestUnreadableSerialKeepsCurrentDefault(t *testing.T) {
	t.Setenv("SOUNDTAP_DEFAULT_NAME", "SoundTap-ST20-123abc")

	_, err := readManufacturingSerial(filepath.Join(t.TempDir(), "missing"), t.TempDir())
	if err == nil {
		t.Fatal("unreadable serial succeeded")
	}

	name, _ := Defaults(new(model.Named(model.ST20)), t.TempDir())
	if name != "SoundTap-ST20-123abc" {
		t.Fatalf("fallback name = %q", name)
	}
}

// The default name says what the box is and which box it is: "SoundTap" plus the last six
// of its MAC, the way every other network device labels itself. The manufacturing serial
// is not it -- it tells its owner nothing and two speakers of one model can only be told
// apart by reading it letter for letter.
func TestDefaultNameIsSoundTapModelAndMACSuffix(t *testing.T) {
	t.Setenv("SOUNDTAP_DEVICE_ID", "020000C3D411")

	st20 := model.Named(model.ST20)

	name, deviceID := Defaults(&st20, t.TempDir())
	if name != "SoundTap ST20 C3D411" {
		t.Fatalf("default name = %q", name)
	}

	if deviceID != "020000C3D411" {
		t.Fatalf("device id = %q", deviceID)
	}

	if shouldInitializeName(&st20, "Living Room", "") {
		t.Fatal("user-set name would be replaced")
	}
	// A speaker still carrying its own serial was never named by anyone: that was the old
	// default. It gets the new one.
	if !shouldInitializeName(&st20, "SERIAL0000000010A", "SERIAL0000000010A") {
		t.Fatal("a stored serial is a default, not a chosen name")
	}

	if shouldInitializeName(&st20, "SERIAL0000000010A", "SN-OTHER") {
		t.Fatal("a name that is not this speaker's serial was chosen by someone")
	}
}

// One box, one name. web.Server.identity applies the same rule, so /api/devices and the
// snapcast host id the init builds cannot disagree about what this speaker is called.
func TestSpeakerIdentityPrefersTheSerial(t *testing.T) {
	t.Parallel()

	if got := Of("SN-12345", "020000A1B231"); got != "SN-12345" {
		t.Fatalf("identity = %q, want the serial", got)
	}

	if got := Of("", "020000A1B231"); got != "020000A1B231" {
		t.Fatalf("identity = %q, want the MAC-derived device id when there is no serial", got)
	}

	if got := Of("", ""); got != "" {
		t.Fatalf("identity = %q, want empty when there is neither", got)
	}
}

// The ST20 uses layout 1: the packaged serial sits at 0x119, between two copies of the
// PCB serial, as on the bench ST20.
func TestST20ManufacturingSerialLayout1(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	proc := filepath.Join(dir, "mtd")

	err := os.WriteFile(proc, []byte(`mtd12: 00040000 00020000 "NAND.Manufacturing-Data"`+"\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	data := make([]byte, packagedSerialOffset+serialFieldSize)
	binary.LittleEndian.PutUint16(data[0:2], 0xb05e)
	binary.LittleEndian.PutUint16(data[2:4], 1)
	binary.LittleEndian.PutUint16(data[4:6], 4)
	copy(data[0x100:], "K0000000000000000000020")
	copy(data[0x119:], "SERIAL0000000020A")
	copy(data[0x132:], "K0000000000000000000020")

	err = os.WriteFile(filepath.Join(dir, "mtd12"), data, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	got, err := readManufacturingSerial(proc, dir)
	if err != nil || got != "SERIAL0000000020A" {
		t.Fatalf("serial = %q, %v", got, err)
	}
}
