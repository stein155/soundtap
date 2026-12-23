// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package identity is what a speaker is called and how it says so: the manufacturing serial,
// the default name and device id, the name a new speaker starts with, and the files and host
// name that publish it to the processes soundtapd does not start.
package identity

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/settings"
)

const (
	manufacturingPartition = "NAND.Manufacturing-Data"
	// Layout 2 (ST10, Wireless Link) keeps the packaged-product serial at 0x1e0 in a
	// 32-byte field; layout 1 (ST20) keeps it at 0x119 in a 25-byte field, right after
	// the 25-byte PCB serial at 0x100. Both read off the bench speakers' NAND backups.
	packagedSerialOffset = 0x1e0
	serialFieldSize      = 32
	v1SerialOffset       = 0x119
	v1SerialFieldSize    = 25
	// manufacturingMagic opens the manufacturing data, little-endian.
	manufacturingMagic = 0xb05e
)

// Why the manufacturing data gave no serial.
var (
	errManufacturingMissing  = errors.New("NAND.Manufacturing-Data is missing from /proc/mtd")
	errManufacturingTooSmall = errors.New("NAND.Manufacturing-Data is too small")
	errManufacturingMagic    = errors.New("invalid manufacturing-data magic")
	errManufacturingLayout   = errors.New("unsupported manufacturing-data layout")
	errSerialInvalid         = errors.New("invalid packaged-product serial")
	errSerialPadding         = errors.New("invalid packaged-product serial padding")
	errSerialEmpty           = errors.New("packaged-product serial is empty")
)

// The sizes and modes of what the speaker's name becomes.
const (
	macSuffixDigits = 6  // the end of the MAC a default name carries
	dnsLabelMax     = 63 // the longest DNS label, so the longest DHCP host name
	nameDirMode     = 0o755
	nameFileMode    = 0o644 // bt.sh and init.d read the names
	hostnameMode    = 0o600
)

// The station and wired interfaces, whose MAC a default device id is: the same two that
// soundtapd's network.go reads addresses from.
const (
	stationIface = "wlan0"
	wiredIface   = "eth0"
)

// NameFiles are where soundtapd publishes the speaker's names for the processes it does not
// start, and how it names the host.
type NameFiles struct {
	// Current is the name the speaker currently answers to, as opposed to Setup. bt.sh
	// reads it for the Bluetooth adapter's alias: without it a phone scanning for speakers
	// finds the hostname, "soundtap", on every one of them.
	Current string
	// Setup is the speaker's out-of-box name, for the setup AP.
	Setup string
	// Hostname is the DHCP hostname init reads before soundtapd runs.
	Hostname string
	// SetHostname sets the kernel's hostname: as root, or through soundtap-root.
	SetHostname func(host []byte) error
}

// SpeakerNameFiles are a speaker's: the names under /run, and hostnameFile, which lies in
// its home. A development run (-dev) moves them into its home and leaves the host's name alone.
func SpeakerNameFiles(hostnameFile string) NameFiles {
	return NameFiles{
		Current:  "/run/soundtap/name",
		Setup:    "/run/soundtap/default-name",
		Hostname: hostnameFile,
		SetHostname: func(host []byte) error {
			return os.WriteFile("/proc/sys/kernel/hostname", host, hostnameMode)
		},
	}
}

// DeviceSerial is the speaker's packaged-product serial from its manufacturing data.
func DeviceSerial() (string, error) { return deviceSerial() }

// deviceSerial reads the manufacturing serial once per process.
//
//nolint:gochecknoglobals // process-wide state: the serial read once, for every caller
var deviceSerial = sync.OnceValues(func() (string, error) {
	return readManufacturingSerial("/proc/mtd", "/dev")
})

func readManufacturingSerial(procMTD, devDir string) (string, error) {
	table, err := os.Open(procMTD)
	if err != nil {
		return "", fmt.Errorf("open partition table: %w", err)
	}

	mtd, err := flash.ParseProcMTD(table)
	_ = table.Close()

	if err != nil {
		return "", fmt.Errorf("parse partition table: %w", err)
	}

	part, ok := mtd[manufacturingPartition]
	if !ok {
		return "", errManufacturingMissing
	}

	if part.Size != 0 && part.Size < packagedSerialOffset+serialFieldSize {
		return "", fmt.Errorf("%w: %d bytes", errManufacturingTooSmall, part.Size)
	}

	dev, err := os.Open(filepath.Join(devDir, fmt.Sprintf("mtd%d", part.Index)))
	if err != nil {
		return "", fmt.Errorf("open %s: %w", manufacturingPartition, err)
	}
	defer dev.Close()

	data := make([]byte, packagedSerialOffset+serialFieldSize)

	_, err = io.ReadFull(dev, data)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", manufacturingPartition, err)
	}

	field, err := serialField(data)
	if err != nil {
		return "", err
	}

	return packagedSerial(field)
}

// serialField is the packaged-product serial's field in the manufacturing data, by layout.
func serialField(data []byte) ([]byte, error) {
	if binary.LittleEndian.Uint16(data[0:2]) != manufacturingMagic {
		return nil, errManufacturingMagic
	}

	switch version, word := binary.LittleEndian.Uint16(data[2:4]), binary.LittleEndian.Uint16(data[4:6]); {
	case version == 2 && word == 0x384:
		return data[packagedSerialOffset : packagedSerialOffset+serialFieldSize], nil
	case version == 1 && word == 4:
		return data[v1SerialOffset : v1SerialOffset+v1SerialFieldSize], nil
	default:
		return nil, errManufacturingLayout
	}
}

// packagedSerial is the printable serial at the start of field, padded with 0x00 or 0xff.
func packagedSerial(field []byte) (string, error) {
	end := len(field)
	for i, char := range field {
		if char == 0 || char == 0xff {
			end = i

			break
		}

		if char < 0x21 || char > 0x7e {
			return "", errSerialInvalid
		}
	}

	for _, pad := range field[end:] {
		if pad != 0 && pad != 0xff {
			return "", errSerialPadding
		}
	}

	if end == 0 {
		return "", errSerialEmpty
	}

	return string(field[:end]), nil
}

// Defaults picks the name a speaker answers to before anyone has named it, and
// the id it reports.
//
// The name is "SoundTap", the model, and the last six hex digits of this speaker's own MAC
// -- "SoundTap ST10 C3D411". It says what the box runs, which box it is, and which model,
// the way the label on the back of every other network device does. It is also the setup
// AP's SSID (the Wi-Fi manager reads the speaker name), so the network a phone sees
// while provisioning names the speaker it belongs to.
//
// The manufacturing serial used to be the default and it was none of that:
// "SERIAL0000000010A" tells its owner nothing, and two speakers of one model can only be
// told apart by reading it letter for letter.
//
// Falling back to the model type keeps a speaker whose MAC cannot be read from becoming
// nameless; SOUNDTAP_DEFAULT_NAME still overrides everything, which is how the init script
// carries a name across a reinstall.
//
// netDir is where the interfaces' MACs are read: /sys/class/net on a speaker.
func Defaults(speakerModel *model.Model, netDir string) (string, string) {
	deviceID := os.Getenv("SOUNDTAP_DEVICE_ID")
	if deviceID == "" {
		deviceID = macDeviceID(speakerModel, netDir)
	}

	name := os.Getenv("SOUNDTAP_DEFAULT_NAME")
	if name == "" {
		name = "SoundTap " + strings.ToUpper(speakerModel.Name)
		if len(deviceID) >= macSuffixDigits {
			name += " " + deviceID[len(deviceID)-macSuffixDigits:]
		}
	}

	if deviceID == "" {
		deviceID = "SOUNDTAP" + strings.ToUpper(speakerModel.Name)
	}

	return name, deviceID
}

// macDeviceID is the MAC of this speaker's own interface as upper-case hex without
// separators. It is what init.d/soundtap exports as SOUNDTAP_DEVICE_ID, and the shape
// stock uses for its own id -- this board's stock firmware reported itself as
// 020000A1B230. Only this fallback path needs it, for a daemon started without that
// environment: without it every speaker of one model answers to "SOUNDTAPST10", and
// two of them on one network are indistinguishable.
//
// The init script normally exports the AM335x's own MAC (mac_id0) instead, which is
// stock's deviceID; this order is its fallback when that cannot be read. The ST20 has
// a wired port that stock itself reports, the others do not.
func macDeviceID(speakerModel *model.Model, netDir string) string {
	order := []string{stationIface, wiredIface}
	if speakerModel.Name == model.ST20 {
		order = []string{wiredIface, stationIface}
	}

	for _, iface := range order {
		data, err := os.ReadFile(filepath.Join(netDir, iface, "address"))
		if err != nil {
			continue
		}

		mac := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(string(data)), ":", ""))
		// All zeroes is what an interface reports before its firmware has loaded.
		if len(mac) != 12 || strings.Trim(mac, "0") == "" {
			continue
		}

		if strings.Trim(mac, "0123456789ABCDEF") != "" {
			continue
		}

		return mac
	}

	return ""
}

func shouldInitializeName(speakerModel *model.Model, stored, serial string) bool {
	if stored == "" || stored == "Bose "+speakerModel.Type+" (SoundTap)" {
		return true
	}
	// The manufacturing serial was the default for a while, so a speaker carrying exactly
	// its own serial was never named by anyone -- replace it. Only the literal serial:
	// somebody who types their serial as a name keeps it, which costs nothing to allow.
	if serial != "" && stored == serial {
		return true
	}

	if speakerModel.Name == model.ST20 && stored == "Bose ST10 (SoundTap)" {
		return true
	}

	prefix := "SoundTap-" + strings.ToUpper(speakerModel.Name) + "-"
	if suffix, ok := strings.CutPrefix(stored, prefix); ok && len(suffix) == 6 {
		for _, c := range suffix {
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}

		return true
	}

	return false
}

// ForBluetooth is what a phone lists: the name soundtapd published, the serial-derived setup
// name before there is one, and "" (BlueZ's hostname) without either.
func (n NameFiles) ForBluetooth() string {
	for _, p := range []string{n.Current, n.Setup} {
		b, err := os.ReadFile(p)
		if err == nil {
			if name := strings.TrimSpace(string(b)); name != "" {
				return name
			}
		}
	}

	return ""
}

// PublishOrWarn records the name the speaker answers to now (publishCurrent), for a caller
// that goes on without the name published: it logs what failed.
func (n NameFiles) PublishOrWarn(name string, log *slog.Logger) {
	err := n.publishCurrent(name)
	if err != nil {
		log.Warn("publish name", "err", err)
	}
}

// PublishHostname gives the kernel name as a DHCP host name, and keeps it in the hostname file
// for init.d.
func (n NameFiles) PublishHostname(name string) error {
	host := dhcpHostname(name)
	if host == "" {
		// A name with nothing DNS-safe left: drop the old room name, or init.d would
		// keep giving the router the name from before the rename. soundtap-<mac6> from
		// the next boot.
		err := os.Remove(n.Hostname)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("drop the old host name: %w", err)
		}

		return nil
	}

	_ = n.SetHostname([]byte(host)) // not root (a development run): the router keeps the old name
	// Every boot publishes the name again: write the flash only when it changed.
	old, err := os.ReadFile(n.Hostname)
	if err != nil || string(old) != host+"\n" {
		return publishName(n.Hostname, host)
	}

	return nil
}

func (n NameFiles) publishSetup(name string) error { return publishName(n.Setup, name) }

// publishCurrent records the name the speaker answers to now, so processes that soundtapd
// does not start -- bt.sh and the BlueZ adapter alias -- can follow a rename. It also
// becomes the host name the speaker gives its router: set now, and kept in the hostname
// file for init.d, which names the host before the first DHCP lease.
func (n NameFiles) publishCurrent(name string) error {
	return errors.Join(n.PublishHostname(name), publishName(n.Current, name))
}

// dhcpHostname turns a speaker name into a DNS label as stock does for its friendly
// name: lowercase a-z, 0-9 and single hyphens, at most 63 characters. "" when nothing
// is left (an all-emoji or all-CJK name); init.d then keeps soundtap-<mac6>.
// Accented Latin letters lose their accent first, so "Küche" becomes "kuche", not "k-che".
func dhcpHostname(name string) string {
	var label strings.Builder

	dash := false

	for _, char := range latinFold().Replace(strings.ToLower(name)) {
		switch {
		case char >= 'a' && char <= 'z' || char >= '0' && char <= '9':
			if dash && label.Len() > 0 {
				label.WriteByte('-')
			}

			dash = false

			label.WriteRune(char)
		default:
			dash = true
		}

		if label.Len() >= dnsLabelMax {
			break
		}
	}

	return strings.TrimRight(label.String()[:min(label.Len(), dnsLabelMax)], "-")
}

// latinFold maps the accented letters of the stock UI languages to plain ASCII.
// A fixed table, not Unicode decomposition: golang.org/x/text is not a dependency.
func latinFold() *strings.Replacer {
	return strings.NewReplacer(
		"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ą", "a", "ă", "a", "æ", "ae",
		"ç", "c", "ć", "c", "č", "c", "ď", "d", "đ", "d",
		"è", "e", "é", "e", "ê", "e", "ë", "e", "ę", "e", "ě", "e",
		"ì", "i", "í", "i", "î", "i", "ï", "i", "ł", "l", "ľ", "l",
		"ñ", "n", "ń", "n", "ň", "n",
		"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "ő", "o", "œ", "oe",
		"ř", "r", "ś", "s", "š", "s", "ș", "s", "ş", "s", "ß", "ss", "ť", "t", "ț", "t", "ţ", "t",
		"ù", "u", "ú", "u", "û", "u", "ü", "u", "ů", "u", "ű", "u",
		"ý", "y", "ÿ", "y", "ź", "z", "ż", "z", "ž", "z",
	)
}

func publishName(path, name string) error {
	err := os.MkdirAll(filepath.Dir(path), nameDirMode)
	if err != nil {
		return fmt.Errorf("publish name: %w", err)
	}

	err = atomicjson.WriteFile(path, []byte(name+"\n"), nameFileMode)
	if err != nil {
		return fmt.Errorf("publish name: %w", err)
	}

	return nil
}

// Of is what this speaker is called by anything that has to remember it
// across a rename or a new DHCP lease: a device list, a group, a proxy route, a snapcast
// host id. The factory serial when the manufacturing partition could be read, and the
// MAC-derived device id when it could not -- the same rule web.Server.Identity applies,
// so /api/devices and the audio layer cannot disagree about what this box is called.
func Of(serial, deviceID string) string {
	if serial != "" {
		return serial
	}

	return deviceID
}

// InitialName gives a new speaker of speakerModel its name and returns the one it goes by.
// stockName reads stock's name on the first start after an install from Bose's software, and
// is nil otherwise.
func InitialName(
	set *settings.Store, speakerModel *model.Model, names NameFiles, serial, name string, stockName func() string,
	log *slog.Logger,
) string {
	// A name equal to the default was never chosen by anyone: the starts after a factory
	// reset store it, and the first start after the next install from stock replaces it.
	stored := set.Get().Name
	if shouldInitializeName(speakerModel, stored, serial) || (stockName != nil && stored == name) {
		// Not fatal: a full or read-only /mnt/nv must not crash-loop soundtapd before
		// the boot is confirmed. The speaker runs under the default name instead.
		// The first boot after an install from Bose's software keeps stock's name.
		first := name

		if stockName != nil {
			if stock := stockName(); stock != "" {
				first = stock
				log.Info("speaker name taken over from stock", "name", stock)
			}
		}

		err := set.SetName(first)
		if err != nil {
			log.Error("initialize speaker name", "err", err)
		}
	}

	err := names.publishSetup(name)
	if err != nil {
		log.Warn("publish setup AP name", "err", err)
	}

	if chosen := set.Get().Name; chosen != "" {
		return chosen
	}

	return name
}
