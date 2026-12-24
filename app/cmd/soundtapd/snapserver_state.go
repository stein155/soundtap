// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
)

// snapserver keeps its clients and groups in server.json and rewrites the whole file
// each time a client's lastSeen moves: every 15 to 30 s, all day. On the flash volume
// that was the one steady writer. So snapserver writes to tmpfs, and the file is kept on
// flash only when something other than lastSeen or a latency changed (a client's volume,
// mute or group). A leader sets its followers' latencies anew while they listen, a
// millisecond at a time as a follower's DAC drifts (multiroom.NextLatency).
const (
	snapserverDataDir = "/run/soundtap/snapserver" // datadir in /etc/snapserver.conf; snapserverKeepDir is in home.go
	snapserverState   = "server.json"
	snapserverKeepAge = time.Minute
)

// Modes of snapserver's state: its directories and the kept copy are soundtapd's own;
// the tmpfs copy is opened to snapserver's user where it cannot be handed over.
const (
	snapserverDirMode    = 0o700
	snapserverFileMode   = 0o600
	snapserverSharedMode = 0o666
)

// snapserverChurn is what snapserver changes all the time, which flash does not keep.
var snapserverChurn = regexp.MustCompile(`"lastSeen":\{[^}]*\}|"latency":-?\d+`)

// seedSnapserverState puts the kept server.json in snapserver's datadir after a boot.
// After a soundtapd restart the tmpfs copy is newer and stays, unless the kept copy is
// gone: a factory reset removed it and restarts soundtapd without a reboot, and the old
// clients and groups must not come back from tmpfs.
func seedSnapserverState(run, keep string, log *slog.Logger) {
	err := os.MkdirAll(run, snapserverDirMode)
	if err != nil {
		log.Warn("mkdir", "path", run, "err", err)

		return
	}

	dst := filepath.Join(run, snapserverState)

	data, err := os.ReadFile(filepath.Join(keep, snapserverState))
	if err != nil {
		// First boot or a factory reset: snapserver starts empty.
		rmErr := os.Remove(dst)
		if rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			log.Warn("clear snapserver state", "err", rmErr)
		}

		return
	}

	// The folder is snapserver's too (snapcast:soundtapd 2770), and snapserver parses what
	// a follower sends: whatever it left under the name is looked at, never followed.
	info, err := os.Lstat(dst)
	if err == nil && info.Mode().IsRegular() {
		return
	}

	if err == nil {
		rmErr := os.Remove(dst)
		if rmErr != nil {
			log.Warn("seed snapserver state", "err", rmErr)

			return
		}
	}

	// O_EXCL makes the file or fails: it never opens a link put there in between.
	file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, snapserverFileMode) //nolint:gosec // dst is a fixed path under /run
	if err != nil {
		log.Warn("seed snapserver state", "err", err)

		return
	}

	_, err = file.Write(data)
	if err == nil && !mayChown() {
		// ownTree cannot hand it to snapserver's user, which rewrites it in place. The
		// directory (snapcast:soundtapd 2770, init.d/soundtap) keeps everyone else out.
		err = file.Chmod(snapserverSharedMode) // reachable only through that directory
	}

	err = errors.Join(err, file.Close())
	if err != nil {
		log.Warn("seed snapserver state", "err", err)
	}
}

// keepSnapserverState copies server.json to flash when it changed apart from snapserverChurn.
func keepSnapserverState(ctx context.Context, run, keep string, log *slog.Logger) {
	// No kept copy (or an unreadable one) compares unequal, so the first change is kept.
	kept, _ := os.ReadFile(filepath.Join(keep, snapserverState))
	last := snapserverChurn.ReplaceAll(kept, nil)

	ticker := time.NewTicker(snapserverKeepAge)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		var err error

		last, err = keepSnapserverOnce(run, keep, last)
		if err != nil {
			log.Warn("keep snapserver state", "err", err)
		}
	}
}

// errSnapserverStatePartial is a server.json read while snapserver was rewriting it.
var errSnapserverStatePartial = errors.New("snapserver state is not whole JSON yet; kept copy left as it is")

// keepSnapserverOnce writes run's server.json to keep when it differs from last, the
// kept copy without snapserverChurn, and returns the new last.
func keepSnapserverOnce(run, keep string, last []byte) ([]byte, error) {
	data, err := readSnapserverState(filepath.Join(run, snapserverState))
	if errors.Is(err, fs.ErrNotExist) {
		return last, nil
	}

	if err != nil {
		return last, fmt.Errorf("read snapserver state: %w", err)
	}

	now := snapserverChurn.ReplaceAll(data, nil)
	if bytes.Equal(now, last) {
		return last, nil
	}
	// snapserver rewrites the file in place: a read during that rewrite gets a part of
	// it, which would replace the good copy and seed the next boot with nothing. The next
	// tick reads it whole.
	if !json.Valid(data) {
		return last, errSnapserverStatePartial
	}

	err = os.MkdirAll(keep, snapserverDirMode)
	if err != nil {
		return last, fmt.Errorf("keep snapserver state: %w", err)
	}

	err = atomicjson.WriteFile(filepath.Join(keep, snapserverState), data, snapserverFileMode)
	if err != nil {
		return last, fmt.Errorf("keep snapserver state: %w", err)
	}

	return now, nil
}

// snapserverStateMax bounds the server.json soundtapd reads: a few hundred bytes per client
// snapserver ever saw, and it forgets the old ones (multiroom.forgetAfter).
const snapserverStateMax = 1 << 20

// errSnapserverStateNotAFile is a server.json that is a link, a FIFO or larger than any real one.
var errSnapserverStateNotAFile = errors.New("snapserver state is not a regular file of a sane size")

// readSnapserverState reads snapserver's server.json from the folder snapserver's user
// owns too. Only a regular file is read, and not through a link: a link there would have
// soundtapd copy any file it may read to flash, and seed it back to snapserver after the
// next boot; a FIFO would hold the keeper for good.
func readSnapserverState(path string) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) //nolint:gosec // a fixed path under /run
	if errors.Is(err, syscall.ELOOP) {
		return nil, errSnapserverStateNotAFile
	} else if err != nil {
		return nil, err //nolint:wrapcheck // the caller tells a missing file from an unreadable one
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errSnapserverStateNotAFile
	}

	data, err := io.ReadAll(io.LimitReader(file, snapserverStateMax+1))
	if err != nil {
		return nil, fmt.Errorf("read snapserver state: %w", err)
	}

	if len(data) > snapserverStateMax {
		return nil, errSnapserverStateNotAFile
	}

	return data, nil
}
