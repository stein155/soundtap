// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/web"
)

// The secrets a speaker holds, each in the file that holds it and again in the logs and
// boot records the support bundle carries.
const (
	homeSSID    = "HomeNet Upstairs"
	homeKey     = "correct horse battery"
	atticSSID   = "Zolder-5G"
	atticKey    = "Tr0ub4dor&3xyz"
	cafeSSID    = "Café Ünïcode"
	wpaPMK      = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"
	knownHex    = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	neighbour   = "BuurmanWifi"
	mqttPass    = "Mqtt-Pa55word!"
	spotifyUser = "anna.devries.1987"
	spotifyBlob = "QVVUSEJMT0Itc2VjcmV0LWJsb2ItZm9yLXRlc3Rpbmc="
	confirmTok  = "c0nf1rm-7f3e9a2b5d"
	household   = "hh-tok-91b2c3d4e5f6"
	soloistKey  = "s0l01st-k3y-5e6f7a8b9c"
	bearer      = "eyJhbGciOiJIUzI1NiJ9.cGF5bG9hZA.c2ln"
	apiKey      = "AKIA-test-1234567"
	streamPass  = "streampass"
	publicIPv4  = "9.9.9.9"
	publicIPv6  = "2606:4700:4700::1111"
	// The router's BSSID, in public Wi-Fi location databases, and a paired phone's address,
	// the second as BlueZ names its object.
	routerBSSID = "c8:0e:14:5a:6b:7c"
	phoneBlueZ  = "dev_60_F4_45_11_22_33"
	localMAC    = "02:00:00:ab:12:34"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// seedSpeaker writes a fake root: /tmp, /run and /mnt/nv as a speaker has them, every
// file the bundle reads seeded with the secrets above. It returns soundtapd's home.
func seedSpeaker(t *testing.T, root string) string {
	t.Helper()

	home := filepath.Join(root, "mnt", "nv", "soundtap")
	// A log line that names every secret outright, in free text where no key= pattern
	// can find it: only knowing the value catches these.
	leaks := strings.Join([]string{
		"[wifi] retrying " + homeSSID + " with " + homeKey,
		"[wifi] saved " + atticSSID + " (" + atticKey + "), " + cafeSSID,
		"[mqtt] broker refused " + mqttPass,
		"[spotify] Authenticated as " + spotifyUser + " blob " + spotifyBlob,
		"[confirm] press token " + confirmTok + " rotated",
		"[api] old household " + household + " ignored",
		"[spotify] soloist: setup-api-key read " + soloistKey,
		"[wifi] pmk " + wpaPMK + " known " + knownHex,
	}, "\n")
	// And the forms a credential takes in a log when nobody told the bundle about it.
	patterns := strings.Join([]string{
		"wpa_supplicant up (ssid=" + homeSSID + ")",
		"wlan0: Trying to associate with SSID '" + neighbour + "'",
		"SSID_B64=" + b64(homeSSID) + " PSK_B64=" + b64(homeKey),
		"Authorization: Bearer " + bearer,
		"weather api_key=" + apiKey,
		"[player] open http://radio:" + streamPass + "@stream.example.com/live",
		"[net] public address " + publicIPv4 + " and " + publicIPv6,
		"[net] lease 192.168.1.42 from 192.168.1.1",
		"wlan0: Associated with " + routerBSSID + " bssid=" + strings.ToUpper(routerBSSID),
		"[bt] /org/bluez/hci0/" + phoneBlueZ + " connected from " + localMAC,
		"plain line kept",
	}, "\n")
	log := leaks + "\n" + patterns + "\n"

	files := map[string]string{
		// A wpa_supplicant configuration with network blocks, and the saved networks.
		"tmp/wpa_supplicant.conf": "ctrl_interface=/var/run/wpa_supplicant\n" +
			"network={\n\tssid=\"" + homeSSID + "\"\n\tpsk=" + wpaPMK +
			"\n}\nnetwork={\n\tssid=" + hex.EncodeToString([]byte(cafeSSID)) + "\n\tpsk=" + knownHex + "\n}\n",
		"mnt/nv/wifi.conf":      "SSID_B64=" + b64(homeSSID) + "\nPSK_B64=" + b64(homeKey) + "\n",
		"mnt/nv/wifi.conf.good": "SSID_B64=" + b64(homeSSID) + "\nPSK_B64=" + b64(homeKey) + "\n",
		"mnt/nv/wifi.conf.known": b64(homeSSID) + " " + b64(homeKey) + " -\n" +
			b64(atticSSID) + " " + b64(atticKey) + " -\n" + b64(cafeSSID) + " - " + knownHex + "\n",
		"mnt/nv/spotify/system/credentials.json": `{"username":"` + spotifyUser +
			`","auth_type":1,"auth_data":"` + spotifyBlob + `"}`,
		"run/soundtap/confirm-token":      confirmTok + "\n",
		"mnt/nv/soundtap/api-token":       household + "\n",
		"mnt/nv/soundtap/soloist/api-key": soloistKey + "\n",
		"mnt/nv/soundtap/settings.json": `{"schemaVersion":1,"name":"Kitchen",` +
			`"mqtt":{"enabled":true,"host":"broker.lan",` +
			`"port":1883,"username":"speaker","password":"` + mqttPass + `"}}`,
		// Every log the bundle carries, and the previous boot's records.
		"tmp/soundtap.log":                            log,
		"tmp/soundtap.log.0":                          log,
		"tmp/soundtap-install.log":                    log,
		"tmp/soundtap-start.log":                      log,
		"run/soundtap/bco-flash.log":                  log,
		"run/soundtap/bco-lan.log":                    log,
		"mnt/nv/soundtap/previous-boot.log":           log,
		"mnt/nv/soundtap/previous-boot.1.log":         log,
		"mnt/nv/soundtap/previous-boot.2.log":         log,
		"mnt/nv/soundtap/current-boot.log":            log,
		"mnt/nv/soundtap-boot.log":                    log,
		"mnt/nv/soundtap-netfail.log":                 log,
		"mnt/nv/soundtap/panic.log":                   "panic: boom\n" + log,
		"mnt/nv/soundtap/last-boot/how":               "panic\n",
		"mnt/nv/soundtap/last-boot/console-ramoops-0": log + "reboot: Restarting system\n",
		"mnt/nv/soundtap/last-boot/dmesg-ramoops-0":   "Panic#1 Part1\n" + log,
	}
	for name, body := range files {
		path := filepath.Join(root, name)

		err := os.MkdirAll(filepath.Dir(path), 0o700)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(path, []byte(body), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	return home
}

// supportBundle fetches the support archive and the plain-text /api/debug, by file name.
func supportBundle(t *testing.T, handler http.Handler) map[string]string {
	t.Helper()

	rec := do(t, handler, "GET", "/api/debug?download=1", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("GET /api/debug?download=1 = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, `filename="soundtap-support-`) || !strings.HasSuffix(cd, `.zip"`) {
		t.Errorf("Content-Disposition = %q", cd)
	}

	archive, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}

	files := map[string]string{}

	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}

		content, err := io.ReadAll(file)
		_ = file.Close()

		if err != nil {
			t.Fatal(err)
		}

		files[entry.Name] = string(content)
	}

	files["GET /api/debug"] = do(t, handler, "GET", "/api/debug", "").Body.String()

	return files
}

// The support archive leaves the speaker for a public issue tracker. Built from a speaker
// whose every file holds secrets, no secret may appear in any file of it, nor in the
// plain-text /api/debug, while the rest of the logs survives.
func TestSupportBundleCarriesNoSecrets(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	home := seedSpeaker(t, root)
	srv, _, _ := newServerAt(t, home)
	srv.SetSystemRootForTest(root)
	files := supportBundle(t, srv.Handler())

	for _, want := range []string{
		"debug.txt", "version.json", "health.json", "kernel.log", "panic.log",
		"logs/tmp/soundtap.log", "logs/tmp/soundtap.log.0", "logs/tmp/soundtap-install.log",
		"logs/run/soundtap/bco-flash.log", "logs/mnt/nv/soundtap/previous-boot.log",
		"logs/mnt/nv/soundtap/previous-boot.2.log", "logs/mnt/nv/soundtap/current-boot.log",
		"logs/mnt/nv/soundtap-boot.log", "logs/mnt/nv/soundtap-netfail.log",
		"last-boot/how", "last-boot/console-ramoops-0", "last-boot/dmesg-ramoops-0",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("archive is missing %s", want)
		}
	}

	spelled := []string{homeSSID, homeKey, atticSSID, atticKey, cafeSSID}
	secrets := make([]string, 0, 22+2*len(spelled))

	secrets = append(secrets,
		homeSSID, homeKey, atticSSID, atticKey, cafeSSID, wpaPMK, knownHex, neighbour,
		mqttPass, spotifyUser, spotifyBlob, confirmTok, household, soloistKey, bearer, apiKey, streamPass,
		publicIPv4, publicIPv6, routerBSSID, strings.ToUpper(routerBSSID), phoneBlueZ, localMAC,
	)
	for _, plain := range spelled {
		secrets = append(secrets, b64(plain), hex.EncodeToString([]byte(plain)))
	}

	for name, body := range files {
		for _, secret := range secrets {
			if strings.Contains(body, secret) {
				t.Errorf("%s carries the secret %q", name, secret)
			}
		}
	}

	// Redacted, not dropped: the lines are still there to read, private addresses too.
	agent := files["logs/tmp/soundtap.log"]
	for _, want := range []string{
		"plain line kept", "[net] lease 192.168.1.42 from 192.168.1.1",
		"[wifi] retrying <wifi-ssid-", "<wifi-key>", "<mqtt-password>", "<spotify-user>",
		"<confirm-token>", "<household-token>", "<spotify-key>", "<public-ip>",
		"wlan0: Associated with <mac-", "/org/bluez/hci0/dev_<mac-",
	} {
		if !strings.Contains(agent, want) {
			t.Errorf("agent log lost %q:\n%s", want, agent)
		}
	}

	if !strings.Contains(files["last-boot/how"], "panic") || !strings.Contains(files["version.json"], `"api"`) ||
		!strings.Contains(files["health.json"], `"warnings"`) ||
		!strings.Contains(files["debug.txt"], "SoundTap debug bundle") {
		t.Error("the archive's summary files are not what /api/debug, /api/version and /api/health say")
	}
}

// No serial leaves the speaker readable, its own nor a peer's, and no peer id: an ST300
// whose factory serial is not its device id and not seventeen characters, an ST20 and an
// ST10 peer by serial, and an ST300 peer whose id is an all-digit MAC, in the discovery
// table, the local id, mDNS host names and avahi lines. Peers that left the table are
// caught where the log names them, and the speaker's own all-digit Wi-Fi MAC where a log
// names it bare. One id keeps one placeholder.
func TestSupportBundleMasksSerials(t *testing.T) {
	t.Parallel()

	const (
		ownSerial = "077932Z7340018" // an ST300's factory serial, fourteen characters
		peerST20  = "073051F81234567AE"
		peerST10  = "069111P81234567AE"
		peerST300 = "001830445566" // a MAC id under an all-digit OUI
		localID   = "soundtap-0cb2b7a1b2c3"
		// Not in the discovery table: unplugged, or seen only in an earlier boot.
		gonePeerMAC    = "001830778899"
		gonePeerSerial = "077932Z7349999"
		ownWiFiMAC     = "001830123456"
	)

	root := t.TempDir()
	home := seedSpeaker(t, root)

	avahi := strings.Join([]string{
		"avahi-daemon[411]: Server startup complete. Host name is soundtap-" + strings.ToLower(peerST20) + ".local.",
		"avahi-daemon[411]: Changing host name to 'SoundTouch-" + peerST10 + "'.",
		"[mdns] peer: Werkkamer on wlan0 (soundtap-" + strings.ToLower(peerST10) + ".local 192.168.1.61:80)",
		"[info] serial " + ownSerial + " model ST300",
		"[multiroom] group " + peerST20 + "," + peerST300,
		"level=INFO msg=\"peer unreachable\" device=" + gonePeerMAC + " err=\"dial tcp: i/o timeout\"",
		"level=INFO msg=\"stock install requested\" device=" + gonePeerSerial + " model=\"SoundTouch 300\"",
		"[multiroom] group " + gonePeerMAC + "," + gonePeerSerial + " speaker_" + gonePeerSerial,
		"[net] wlan0 " + ownWiFiMAC + " up",
	}, "\n")

	err := os.WriteFile(filepath.Join(root, "tmp", "soundtap.log"), []byte(avahi+"\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = os.MkdirAll(filepath.Join(root, "sys", "class", "net", "wlan0"), 0o700)
	if err == nil {
		err = os.WriteFile(filepath.Join(root, "sys", "class", "net", "wlan0", "address"),
			[]byte("00:18:30:12:34:56\n"), 0o600)
	}

	if err != nil {
		t.Fatal(err)
	}

	srv, _, _ := newServerWith(t, home, func(o *web.Options) {
		o.Speaker.Serial = ownSerial
		o.Multiroom.LocalID = localID
	})
	srv.SetSystemRootForTest(root)

	for i, id := range []string{peerST20, peerST10, peerST300} {
		srv.SetDevice(web.Device{
			ID: id, Name: "Peer", Model: "SoundTouch", Firmware: "", IP: "192.168.1." + strconv.Itoa(50+i),
			Port: 80, Departure: false, Capabilities: nil,
		})
	}

	files := supportBundle(t, srv.Handler())

	for name, body := range files {
		lower := strings.ToLower(body)
		for _, id := range []string{
			ownSerial, peerST20, peerST10, peerST300, "0cb2b7a1b2c3", gonePeerMAC, gonePeerSerial, ownWiFiMAC,
		} {
			if strings.Contains(lower, strings.ToLower(id)) {
				t.Errorf("%s carries the id %q", name, id)
			}
		}
	}

	// The peer line and the log name one serial with one placeholder.
	debug := files["debug.txt"]
	for line := range strings.SplitSeq(debug, "\n") {
		if !strings.HasPrefix(line, "peer       : <") {
			continue
		}

		label := line[len("peer       : ") : strings.Index(line, ">")+1]
		if !strings.Contains(files["logs/tmp/soundtap.log"], label) {
			t.Errorf("%s of the peer line is not in the log:\n%s", label, files["logs/tmp/soundtap.log"])
		}
	}

	if log := files["logs/tmp/soundtap.log"]; !strings.Contains(log, "device=<mac-") ||
		!strings.Contains(log, "device=<serial-") || !strings.Contains(log, "speaker_<serial-") {
		t.Errorf("departed peers lost their structure:\n%s", log)
	}

	if !strings.Contains(debug, "local id   : soundtap-<mac-") {
		t.Errorf("local id lost its structure:\n%s", debug)
	}
}
