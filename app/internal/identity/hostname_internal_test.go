// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package identity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDHCPHostname(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"Keuken":                       "keuken",
		"Living Room 2":                "living-room-2",
		"  --Zolder!!  ":               "zolder",
		"Ronald's kamer":               "ronald-s-kamer",
		"キッチン":                         "",
		"Küche":                        "kuche",
		"Salle à manger":               "salle-a-manger",
		"Łazienka Żółta":               "lazienka-zolta",
		strings.Repeat("a", 70):        strings.Repeat("a", 63),
		strings.Repeat("a", 62) + " b": strings.Repeat("a", 62),
	} {
		if got := dhcpHostname(input); got != want {
			t.Errorf("dhcpHostname(%q) = %q, want %q", input, got, want)
		}
	}
}

// tempNames are name files in dir, with a hostname nothing sets.
func tempNames(dir string) NameFiles {
	return NameFiles{
		Current: filepath.Join(dir, "name"), Setup: filepath.Join(dir, "default-name"),
		Hostname: filepath.Join(dir, "hostname"), SetHostname: func([]byte) error { return nil },
	}
}

func TestPublishHostname(t *testing.T) {
	t.Parallel()

	names := tempNames(t.TempDir())

	var set string

	names.SetHostname = func(b []byte) error {
		set = string(b)

		return nil
	}

	err := names.PublishHostname("Werk Kamer")
	if err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(names.Hostname)
	if err != nil || string(b) != "werk-kamer\n" || set != "werk-kamer" {
		t.Fatalf("hostname file %q (%v), set %q", b, err, set)
	}
}

func TestPublishHostnameSkipsUnchangedFile(t *testing.T) {
	t.Parallel()

	names := tempNames(t.TempDir())

	err := names.PublishHostname("Keuken")
	if err != nil {
		t.Fatal(err)
	}

	past := time.Unix(1, 0)

	err = os.Chtimes(names.Hostname, past, past)
	if err != nil {
		t.Fatal(err)
	}

	err = names.PublishHostname("Keuken")
	if err != nil {
		t.Fatal(err)
	}

	st, err := os.Stat(names.Hostname)
	if err != nil || !st.ModTime().Equal(past) {
		t.Fatalf("unchanged name rewrote the file: %v %v", st, err)
	}
}

func TestPublishHostnameDropsOldNameForUnusableName(t *testing.T) {
	t.Parallel()

	names := tempNames(t.TempDir())

	err := names.PublishHostname("Keuken")
	if err != nil {
		t.Fatal(err)
	}

	err = names.PublishHostname("キッチン")
	if err != nil {
		t.Fatal(err)
	}

	_, err = os.Stat(names.Hostname)
	if !os.IsNotExist(err) {
		t.Fatalf("old room name survived a rename to a name with no DNS characters: %v", err)
	}

	err = names.PublishHostname("キッチン")
	if err != nil {
		t.Fatalf("no file to drop reported %v", err)
	}
}

// A hostname that cannot be kept for init.d is reported, not dropped.
func TestPublishHostnameReportsWriteFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")

	err := os.WriteFile(blocker, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	names := tempNames(dir)
	names.Hostname = filepath.Join(blocker, "hostname")

	err = names.PublishHostname("Keuken")
	if err == nil {
		t.Fatal("a hostname file that cannot be written reported no error")
	}
}
