// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package oled

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestFramebufferBackupRestore(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "fb0")

	orig := bytes.Repeat([]byte{7}, Width*Height)

	err := os.WriteFile(path, orig, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	framebuffer := NewFramebuffer(path)

	err = framebuffer.Draw(make([]byte, 10))
	if err == nil {
		t.Fatal("short frame accepted")
	}

	frame := bytes.Repeat([]byte{200}, Width*Height)

	err = framebuffer.Draw(frame)
	if err != nil {
		t.Fatal(err)
	}

	if b, _ := os.ReadFile(path); !bytes.Equal(b, frame) {
		t.Fatal("frame not written")
	}
	// second draw must not overwrite the backup with our own frame
	err = framebuffer.Draw(frame)
	if err != nil {
		t.Fatal(err)
	}

	err = framebuffer.Restore()
	if err != nil {
		t.Fatal(err)
	}

	if b, _ := os.ReadFile(path); !bytes.Equal(b, orig) {
		t.Fatal("original contents not restored")
	}
	// restore without draw is a no-op
	err = framebuffer.Restore()
	if err != nil {
		t.Fatal(err)
	}

	if b, _ := os.ReadFile(path); !bytes.Equal(b, orig) {
		t.Fatal("no-op restore changed contents")
	}
}

func TestParseSPIPath(t *testing.T) {
	t.Parallel()

	if got, ok := parseSPIPath("spidev:/dev/spidev1.0"); !ok || got != "/dev/spidev1.0" {
		t.Fatalf("got %q, %v", got, ok)
	}

	for _, path := range []string{"/dev/fb0", "spidev:"} {
		if _, ok := parseSPIPath(path); ok {
			t.Fatalf("accepted %q", path)
		}
	}
}

func TestPackFrame(t *testing.T) {
	t.Parallel()

	got := packFrame([]byte{0x12, 0x34, 0xab, 0xcd})

	want := []byte{0x31, 0xca}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %x, want %x", got, want)
	}
}

func TestParseSPIPins(t *testing.T) {
	t.Parallel()

	pins, err := parseSPIPins("spidev:/dev/spidev1.0")
	if err != nil || pins != st20Pins() {
		t.Fatalf("no pins named = %+v, %v; want the ST20's", pins, err)
	}

	path := "spidev:/dev/spidev1.0?ce=gpio0_12&reset=gpio2_9&dc=gpio2_12"

	want := spiPins{ce: gpioLine{0, 12}, reset: gpioLine{2, 9}, dc: gpioLine{2, 12}}

	pins, err = parseSPIPins(path)
	if err != nil || pins != want {
		t.Fatalf("parseSPIPins(%q) = %+v, %v; want %+v", path, pins, err, want)
	}

	if dev, ok := parseSPIPath(path); !ok || dev != "/dev/spidev1.0" {
		t.Fatalf("parseSPIPath(%q) = %q, %v", path, dev, ok)
	}

	for _, bad := range []string{
		"spidev:/d?ce=gpio0_12&reset=gpio2_9",
		"spidev:/d?ce=gpio4_1&reset=gpio2_9&dc=gpio2_12",
		"spidev:/d?ce=x&reset=gpio2_9&dc=gpio2_12",
	} {
		_, err := parseSPIPins(bad)
		if err == nil {
			t.Errorf("parseSPIPins(%q) accepted", bad)
		}
	}
}

// A dark panel is reset and gets the whole init. A panel already lit by U-Boot's boot frame
// (its reset line left driven high) is taken over without a blank: no reset, which clears the
// controller and switches the display off, and no early contrast change.
func TestPanelStartKeepsALitPanel(t *testing.T) {
	t.Parallel()

	var state panelState

	pulse, init := state.panelStart(false, false)
	if !pulse || len(init) == 0 || init[0] != cmdOff {
		t.Fatalf("dark panel: reset %v, init starts %#x, want a reset and display-off first", pulse, init[0])
	}

	pulse, lit := state.panelStart(true, false)
	if pulse {
		t.Error("lit panel: reset pulsed, which blanks it")
	}

	for _, cmd := range lit {
		if cmd == cmdOff {
			t.Fatalf("lit panel: the init switches the display off: % x", lit)
		}
	}

	want := bytes.Replace(init[1:], []byte{cmdContrast, FullContrast}, nil, 1)
	if !bytes.Equal(lit, want) {
		t.Errorf("lit panel: init % x, want % x", lit, want)
	}
}

// drivenHigh reads a sysfs GPIO: only an output at 1 counts as a panel brought up before.
func TestDrivenHighReadsTheLine(t *testing.T) {
	t.Parallel()

	for _, line := range []struct {
		direction, value string
		want             bool
	}{
		{"out\n", "1\n", true},
		{"out\n", "0\n", false},
		{"in\n", "1\n", false},
		{"", "", false},
	} {
		dir := t.TempDir()

		if line.direction != "" {
			for name, body := range map[string]string{"direction": line.direction, "value": line.value} {
				err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}
		}

		if got := drivenHigh(dir); got != line.want {
			t.Errorf("direction %q value %q: drivenHigh %v, want %v", line.direction, line.value, got, line.want)
		}
	}
}

// The panel is set up exactly as stock's kernel does it for the ST20's panel (oled_type 0, the
// ssd_spi driver's first table, 48 bytes at 0x5f2eac of the unpacked 27.0.6 kernel): the same
// contrast (0x85), phase lengths, second precharge and grey table. Stock sends no contrast
// after it, in standby or anywhere else, so a grey level is as bright on SoundTap as on stock
// (docs/hardware/st20/standby-clock.md).
func TestInitIsStocks(t *testing.T) {
	t.Parallel()

	stock := []byte{
		0xae, 0x15, 0x00, 0x3f, 0x75, 0x00, 0x63, 0x81, 0x85, 0xa0, 0x53, 0xa2, 0x1c, 0xa1, 0x00, 0xa4,
		0xa8, 0x63, 0xab, 0x01, 0xb1, 0x16, 0xb3, 0x90, 0xb6, 0x0f, 0xbc, 0x07, 0xbe, 0x00, 0xd5, 0x63,
		0xb8, 0x03, 0x06, 0x08, 0x0b, 0x0e, 0x12, 0x16, 0x1b, 0x1f, 0x24, 0x29, 0x2e, 0x33, 0x39, 0x3f,
	}
	if got := panel0.oledInit(); !bytes.Equal(got, stock) {
		t.Errorf("init % x\nstock's % x", got, stock)
	}

	if panel0.contrastFor(0) != 0x85 {
		t.Errorf("an unfaded frame has contrast %#x, stock's is 0x85", panel0.contrastFor(0))
	}
}

// packFrame converts an 8-bit grayscale frame to the panel's wire format: two
// horizontally-adjacent pixels per byte, each as the high nibble of its level.
// The even pixel lands in the low nibble, the odd pixel in the high nibble.
func packFrame(pix []byte) []byte {
	wire := make([]byte, len(pix)/pixelsPerByte)
	for i := range wire {
		wire[i] = pix[pixelsPerByte*i]>>nibbleBits | pix[pixelsPerByte*i+1]&highNibble
	}

	return wire
}

func TestBootPanel(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		"soundtap.oled_type=1 soundtap.oled_type=0", "soundtap.oled_type=1 soundtap.oled_type=bad",
		"", "soundtap.oled_type=0", "soundtap.oled_type=2",
		"x soundtap.oled_type=10", "other.soundtap.oled_type=1", "oled_type=1",
	} {
		if bootPanel(line) != panel0 {
			t.Errorf("%q should use type 0", line)
		}
	}

	kind := bootPanel("root=ubi0:rootfs soundtap.oled_type=0 soundtap.oled_type=1 soundtap.env=redundant\n")
	if kind != panel1 || kind.contrastFor(0) != 0x9c || kind.contrastFor(0.5) != 78 || kind.contrastFor(1) != 0 {
		t.Fatal("type 1 must fade from its own full contrast")
	}
}

// Both stages use the exact tables from the decompressed 27.0.6 kernel
// at offsets 0x5f2eac and 0x5f2edc, including the extra B9 in type 1.
func TestPanelTables(t *testing.T) {
	t.Parallel()

	patch, err := os.ReadFile("../../os/bootloader/uboot/uboot-2026.07-st20-splash.patch")
	if err != nil {
		t.Fatal(err)
	}

	for kind, want := range map[panelKind]string{
		panel0: "70784be2455865b3cef7dcd70a583c037f027c5528dde5d2040caf5784ece99c",
		panel1: "c37f8078fe0d6443f053f0b2f260c406b82cef702724c451ac9d75a46bb29a8b",
	} {
		var state panelState

		state.kind = kind
		reset, cold := state.panelStart(false, false)

		pulse, warm := state.panelStart(true, false)
		expected := bytes.Replace(cold[1:], cold[7:9], nil, 1)

		expected = bytes.Replace(expected, []byte{0xb9}, nil, 1)
		if !reset || pulse || cold[0] != cmdOff || !bytes.Equal(expected, warm) {
			t.Errorf("type %d: unexpected cold or warm initialization", kind)
		}

		if fmt.Sprintf("%x", sha256.Sum256(cold)) != want {
			t.Errorf("type %d: runtime differs from stock", kind)
		}

		_, table, found := strings.Cut(string(patch), fmt.Sprintf("static const u8 init%d[] = {", kind))

		table, _, closed := strings.Cut(table, "};")
		if !found || !closed {
			t.Fatalf("type %d: missing splash table", kind)
		}

		splash := make([]byte, 0, len(cold))

		for _, token := range regexp.MustCompile("0x[0-9a-f]{2}").FindAllString(table, -1) {
			value, err := strconv.ParseUint(token, 0, 8)
			if err != nil {
				t.Fatal(err)
			}

			splash = append(splash, byte(value))
		}

		if !bytes.Equal(splash, cold) {
			t.Errorf("type %d: splash and runtime differ", kind)
		}
	}
}
