// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A factory reset closes the stores, removes their files and restarts. In the seconds
// before the restart, a paired client's request must not write paired-clients.json back
// (its lastUsed), and the outputs must be told to write no more.
func TestCloseHistoryStopsTheWritersAReset(t *testing.T) {
	t.Parallel()

	srv, out := outputsServer(&fakeMultiroom{})
	srv.pairs = openPairedClients(filepath.Join(t.TempDir(), pairedClientsFile))

	_, token, err := srv.pairs.add("Home Assistant", time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	err = srv.CloseHistory()
	if err != nil {
		t.Fatal(err)
	}

	// What the reset does next.
	err = os.Remove(srv.pairs.path)
	if err != nil {
		t.Fatal(err)
	}

	// lastUsed is an hour old: a match would write it. The previous owner's token no longer
	// skips the press either.
	if id := srv.pairs.match(token, time.Now()); id != "" {
		t.Errorf("the paired token still passes after the stores closed for a reset: %s", id)
	}

	_, err = os.Stat(srv.pairs.path)
	if !os.IsNotExist(err) {
		t.Errorf("paired-clients.json is back after the reset removed it: %v", err)
	}

	if !out.closed {
		t.Error("the outputs were not closed: they write outputs.json back once a second")
	}
}
