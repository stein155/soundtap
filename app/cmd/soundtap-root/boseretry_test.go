// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"errors"
	"html"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/update"
)

// captured is the url the ST10's record holds.
const captured = "https://github.com/stein155/soundtap/releases/download/v0.1.0-alpha.34/SoundTap-0.1.0-alpha.34.stu"

// retryFixture is the file as an ST10 had it after Add speaker installed alpha.34.
const retryFixture = "testdata/SoftwareUpdateUrlRetry.xml.dat"

// record is the ST10's record with its url replaced.
func record(t *testing.T, address string) []byte {
	t.Helper()

	data, err := os.ReadFile(retryFixture)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Contains(data, []byte(`url="`+captured+`"`)) {
		t.Fatal("fixture changed")
	}

	return bytes.Replace(data, []byte(captured), []byte(html.EscapeString(address)), 1)
}

// The file the ST10 really had goes, and its URL is reported.
func TestForgetBoseRetryST10(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(retryFixture)
	if err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(t.TempDir(), "SoftwareUpdateUrlRetry.xml.dat")

	err = os.WriteFile(file, data, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	removed, err := forgetBoseRetry(file)
	if err != nil || removed != captured {
		t.Fatalf("%q, %v", removed, err)
	}

	_, err = os.Stat(file)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file stayed: %v", err)
	}
}

func TestForgetBoseRetry(t *testing.T) {
	t.Parallel()

	const releases = "https://github.com/stein155/soundtap/releases/download/"

	for _, want := range []struct {
		name string
		url  string
		gone bool
	}{
		{"release STU", releases + "v0.1.0-alpha.34/SoundTap-0.1.0-alpha.34.stu", true},
		{"old release name", releases + "os-v0.1.0-alpha.22/SoundTap-Core-0.1.0-alpha.22.stu", true},
		{"add speaker feed", "https://github.com/stein155/soundtap/releases/download/v0.1.0-alpha.34/soundtouch", true},
		{"install.sh feed", "https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch", true},
		{"package over http from a peer", "http://192.168.1.20/SoundTap-0.1.0-alpha.34.stu", true},
		{"Bose's own update", "https://downloads.bose.com/ced/soundtouch/lisa/index.xml", false},
		{"another project's STU", "https://example.com/firmware/Update.stu", false},
		{"not a URL Bose fetches", "file:///SoundTap-0.1.0.stu", false},
		{"package name only in the query", "https://downloads.bose.com/a?b=1&c=SoundTap-1.stu", false},
	} {
		t.Run(want.name, func(t *testing.T) {
			t.Parallel()

			file := filepath.Join(t.TempDir(), "SoftwareUpdateUrlRetry.xml.dat")

			err := os.WriteFile(file, record(t, want.url), 0o644)
			if err != nil {
				t.Fatal(err)
			}

			removed, err := forgetBoseRetry(file)
			if err != nil {
				t.Fatal(err)
			}

			_, statErr := os.Stat(file)
			gone := errors.Is(statErr, os.ErrNotExist)

			if gone != want.gone || (removed != "") != want.gone {
				t.Fatalf("removed %q, file gone %v; want gone %v", removed, gone, want.gone)
			}

			if want.gone && removed != want.url {
				t.Fatalf("reported %q, want %q", removed, want.url)
			}
		})
	}
}

// A record that does not parse stays, and says so; no file is no work.
func TestForgetBoseRetryKeepsWhatItCannotRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	removed, err := forgetBoseRetry(filepath.Join(dir, "absent"))
	if err != nil || removed != "" {
		t.Fatalf("absent file: %q, %v", removed, err)
	}

	stu := "https://github.com/stein155/soundtap/releases/download/v1/SoundTap-1.stu"
	good := string(record(t, stu))

	for name, data := range map[string]string{
		"truncated":     good[:120],
		"protobuf":      "\x0a\x05https",
		"no url":        `<SoftwareUpdateUrlRetry size="1" />`,
		"empty url":     `<SoftwareUpdateUrlRetry url="" />`,
		"two urls":      `<SoftwareUpdateUrlRetry url="` + stu + `" url="` + stu + `" />`,
		"two records":   good + `<SoftwareUpdateUrlRetry url="` + stu + `" />`,
		"other element": `<SoftwareUpdate url="` + stu + `" />`,
		"namespaced":    `<b:SoftwareUpdateUrlRetry xmlns:b="x" url="` + stu + `" />`,
		"child":         `<SoftwareUpdateUrlRetry url="` + stu + `"><x/></SoftwareUpdateUrlRetry>`,
		"text":          `<SoftwareUpdateUrlRetry url="` + stu + `">x</SoftwareUpdateUrlRetry>`,
		"processing":    `<?foo?><SoftwareUpdateUrlRetry url="` + stu + `" />`,
		"comment":       `<!-- x --><SoftwareUpdateUrlRetry url="` + stu + `" />`,
		"not UTF-8":     "<SoftwareUpdateUrlRetry url=\"" + stu + "\xff\" />",
		"too large":     good + strings.Repeat(" ", boseRetryMax),
	} {
		file := filepath.Join(dir, name)

		err = os.WriteFile(file, []byte(data), 0o644)
		if err != nil {
			t.Fatal(err)
		}

		removed, err = forgetBoseRetry(file)
		if err == nil || removed != "" {
			t.Errorf("%s: %q, %v; want an error", name, removed, err)
		}

		_, err = os.Stat(file)
		if err != nil {
			t.Errorf("%s: removed: %v", name, err)
		}
	}

	// A link to a record that would go is not followed: link and record both stay.
	target := filepath.Join(dir, "target")

	err = os.WriteFile(target, record(t, stu), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(dir, "link")

	err = os.Symlink(target, link)
	if err != nil {
		t.Fatal(err)
	}

	removed, err = forgetBoseRetry(link)
	if err == nil || removed != "" {
		t.Fatalf("link: %q, %v; want an error", removed, err)
	}

	for _, kept := range []string{link, target} {
		_, err = os.Lstat(kept)
		if err != nil {
			t.Errorf("%s: removed: %v", kept, err)
		}
	}
}

// A FIFO or a directory at the path is refused, and a FIFO without a writer does not hold
// the boot.
func TestForgetBoseRetryRefusesIrregular(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")

	err := syscall.Mkfifo(fifo, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	sub := filepath.Join(dir, "dir")

	err = os.Mkdir(sub, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{fifo, sub} {
		done := make(chan error, 1)

		go func() {
			_, forgetErr := forgetBoseRetry(path)
			done <- forgetErr
		}()

		select {
		case err = <-done:
			if !errors.Is(err, errIrregular) {
				t.Errorf("%s: %v; want %v", path, err, errIrregular)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still open after 5 s", path)
		}

		_, err = os.Lstat(path)
		if err != nil {
			t.Errorf("%s: removed: %v", path, err)
		}
	}
}

// Every SoundTap feed and release lives in update.Repo; a rename must move boseRetryRepo too.
func TestBoseRetryRepoIsUpdateRepo(t *testing.T) {
	t.Parallel()

	if want := "/" + strings.ToLower(update.Repo) + "/"; boseRetryRepo != want {
		t.Fatalf("boseRetryRepo %q, update.Repo gives %q", boseRetryRepo, want)
	}
}
