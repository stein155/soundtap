// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web //nolint:testpackage // needs the server internals, and ADR 0120 names this file

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// multiroom-server, paired-clients.json and multiroom-leading live in this package, so their
// part of the /mnt/nv fixture sets is tested here; app/cmd/soundtapd/nvstate_test.go has the
// rest (ADR 0120).
func TestNVMultiroomServerFixtures(t *testing.T) {
	t.Parallel()

	const host, deviceID = "192.168.1.20", "P12345678"

	srv := testServer()
	srv.homeDir, srv.log = t.TempDir(), quiet()

	err := srv.setFollow(host, deviceID)
	if err != nil {
		t.Fatal(err)
	}

	written, _ := os.ReadFile(srv.multiroomServerPath())

	sets, _ := filepath.Glob("../../testdata/nv-*/soundtap")
	if len(sets) == 0 {
		t.Fatal("no fixture sets")
	}

	for idx, home := range sets {
		b, err := os.ReadFile(filepath.Join(home, "multiroom-server"))
		if err != nil {
			t.Fatal(err)
		}
		// The last set in name order is the newest: what this build writes (nvCurrent there).
		if idx == len(sets)-1 && !bytes.Equal(b, written) {
			t.Errorf("%s: this build writes %q; a format change needs a migration (ADR 0120)", home, written)
		}

		r := testServer()

		r.homeDir, r.log = home, quiet()
		if h, d := r.Follow(); h != host || d != deviceID {
			t.Errorf("%s: follows %q/%q, want %q/%q", home, h, d, host, deviceID)
		}
	}
}

// nvFixtureToken is the token of the paired client in the fixture sets.
const nvFixtureToken = "fixture-token"

// nvFixtureClient is the paired client this build writes for the fixture sets.
func nvFixtureClient() pairedClient {
	sum := sha256.Sum256([]byte(nvFixtureToken))

	return pairedClient{
		ID: "0a1b2c3d", Name: "Home Assistant", SHA256: hex.EncodeToString(sum[:]),
		Created:  time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		LastUsed: time.Date(2026, 12, 20, 18, 30, 0, 0, time.UTC),
	}
}

// A paired client of an earlier release keeps passing the hold with its token.
func TestNVPairedClientsFixtures(t *testing.T) {
	t.Parallel()

	mine := &pairedClients{
		path: filepath.Join(t.TempDir(), pairedClientsFile), clients: []pairedClient{nvFixtureClient()},
	}

	err := mine.save()
	if err != nil {
		t.Fatal(err)
	}

	written, _ := os.ReadFile(mine.path)

	sets, _ := filepath.Glob("../../testdata/nv-*/soundtap")
	if len(sets) == 0 {
		t.Fatal("no fixture sets")
	}

	for idx, home := range sets {
		fixture, err := os.ReadFile(filepath.Join(home, pairedClientsFile))
		if err != nil {
			t.Fatal(err)
		}

		if idx == len(sets)-1 && !bytes.Equal(fixture, written) {
			t.Errorf("%s: this build writes %s; a format change needs a migration (ADR 0120)", home, written)
		}

		// A copy: a match writes lastUsed back.
		path := filepath.Join(t.TempDir(), pairedClientsFile)

		err = os.WriteFile(path, fixture, pairedFileMode)
		if err != nil {
			t.Fatal(err)
		}

		pc := openPairedClients(path)
		if pc.LoadErr() != nil {
			t.Errorf("%s: %v", home, pc.LoadErr())
		}

		if id := pc.match(nvFixtureToken, time.Now()); id != nvFixtureClient().ID {
			t.Errorf("%s: the paired token matches %q, want %q", home, id, nvFixtureClient().ID)
		}
	}
}

// A speaker that led a group before an update counts as leading at its first start after it.
func TestNVMultiroomLeadingFixtures(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.homeDir, srv.log = t.TempDir(), quiet()
	srv.noteListen(netip.MustParseAddr("192.168.1.21"))

	written, err := os.ReadFile(srv.leadingPath())
	if err != nil {
		t.Fatal(err)
	}

	sets, _ := filepath.Glob("../../testdata/nv-*/soundtap")
	for idx, home := range sets {
		b, err := os.ReadFile(filepath.Join(home, "multiroom-leading"))
		if err != nil {
			t.Fatal(err)
		}

		if idx == len(sets)-1 && !bytes.Equal(b, written) {
			t.Errorf("%s: this build writes %q; a format change needs a migration (ADR 0120)", home, written)
		}

		r := testServer()
		r.homeDir, r.log = home, quiet()

		if !r.leadingMarked() {
			t.Errorf("%s: the leading marker is not seen", home)
		}
	}
}
