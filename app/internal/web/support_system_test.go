// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// supportArchiveFiles fetches GET /api/debug?download=1 from a speaker rooted at root and
// returns its files by name.
func supportArchiveFiles(t *testing.T, root string) map[string]string {
	t.Helper()

	home := seedSpeaker(t, root)
	srv, _, _ := newServerAt(t, home)
	srv.SetSystemRootForTest(root)

	rec := do(t, srv.Handler(), "GET", "/api/debug?download=1", "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/debug?download=1 = %d", rec.Code)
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

		body, err := io.ReadAll(file)
		_ = file.Close()

		if err != nil {
			t.Fatal(err)
		}

		files[entry.Name] = string(body)
	}

	return files
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for name, body := range files {
		path := filepath.Join(root, name)

		err := os.MkdirAll(filepath.Dir(path), 0o700)
		if err == nil {
			err = os.WriteFile(path, []byte(body), 0o600)
		}

		if err != nil {
			t.Fatal(err)
		}
	}
}

// A release's hardware report takes its mounts, network and RF configuration evidence from
// the support archive of a production speaker: the kernel's own views go in as they are,
// through the redactor, and the WiLink's board configuration names the loaded file and the
// digest of every region file.
func TestSupportArchiveCarriesSystemViews(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	boardDF := "board configuration DF"
	trie := "Main:\n  +-- 0.0.0.0/0 3 0 5\n     |-- 192.168.1.42\n        /32 host LOCAL\n" +
		"     |-- " + publicIPv4 + "\n"
	writeTree(t, root, map[string]string{
		"proc/1/mounts":     "ubi1:persistent_volume /mnt/nv ubifs rw,relatime 0 0\n",
		"proc/net/dev":      "Inter-|   Receive\n wlan0: 1234 5 0 0 0 0 0 0 4321 6 0 0 0 0 0 0\n",
		"proc/net/fib_trie": trie,
		"proc/net/wireless": "Inter-| sta-|   Quality\n wlan0: 0000   55.  -55.  -256        0      0      0\n",
		"lib/firmware/ti-connectivity/wl18xx-conf.binDF": boardDF,
		"lib/firmware/ti-connectivity/wl18xx-conf.binJP": "board configuration JP",
		"sys/module/firmware_class/parameters/path":      "/run/soundtap-root/firmware\n",
	})

	link := filepath.Join(root, "run", "soundtap-root", "firmware", "ti-connectivity", "wl18xx-conf.bin")

	err := os.MkdirAll(filepath.Dir(link), 0o700)
	if err == nil {
		err = os.Symlink("/lib/firmware/ti-connectivity/wl18xx-conf.binDF", link)
	}

	// The kernel's links: /proc/self names the reader's process, and /proc/mounts is a link
	// into it.
	if err == nil {
		err = os.Symlink("1", filepath.Join(root, "proc", "self"))
	}

	if err == nil {
		err = os.Symlink("self/mounts", filepath.Join(root, "proc", "mounts"))
	}

	if err != nil {
		t.Fatal(err)
	}

	files := supportArchiveFiles(t, root)

	if !strings.Contains(files["system/mounts"], "ubi1:persistent_volume /mnt/nv ubifs") {
		t.Errorf("system/mounts = %q", files["system/mounts"])
	}

	netDev, wireless := files["system/net-dev"], files["system/net-wireless"]
	if !strings.Contains(netDev, "wlan0: 1234") || !strings.Contains(wireless, "-55.") {
		t.Errorf("interfaces or link quality missing: %q %q", netDev, wireless)
	}

	got := files["system/net-fib_trie"]
	if !strings.Contains(got, "192.168.1.42") || strings.Contains(got, publicIPv4) ||
		!strings.Contains(got, "<public-ip>") {
		t.Errorf("fib_trie should keep the private address and scrub the public one: %q", got)
	}

	sum := sha256.Sum256([]byte(boardDF))
	digest := hex.EncodeToString(sum[:])

	conf := files["system/wl18xx-conf.txt"]
	for _, want := range []string{
		"-> /lib/firmware/ti-connectivity/wl18xx-conf.binDF",
		"loaded      : " + digest,
		"search path : /run/soundtap-root/firmware",
		digest + "  wl18xx-conf.binDF",
		"  wl18xx-conf.binJP",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("system/wl18xx-conf.txt lacks %q:\n%s", want, conf)
		}
	}
}

// A model without a WiLink (the ST20) and a tree without the kernel's views get no system
// files, and the archive is still made.
func TestSupportArchiveWithoutSystemViews(t *testing.T) {
	t.Parallel()

	files := supportArchiveFiles(t, t.TempDir())

	for name := range files {
		if strings.HasPrefix(name, "system/") {
			t.Errorf("unexpected %s in an archive from a tree without it", name)
		}
	}

	if _, ok := files["debug.txt"]; !ok {
		t.Error("the archive lost debug.txt")
	}
}
