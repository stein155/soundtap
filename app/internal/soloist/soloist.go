// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

// Package soloist sets up Spotify Soloist, Spotify's own Connect receiver: the owner's
// personal API key, and the program itself, which Spotify does not let anyone redistribute,
// so each speaker downloads it from Spotify and keeps it up to date. Running it is
// soundtapd's (Hooks); this package holds where it lives and gets it there.
package soloist

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
)

// Where Soloist lives. The program is soundtapd's to replace; its own files (device
// identity, the key, the Connect session) are in Home, in librespot's tree, which only
// Spotify's user may write and a factory reset empties.
const (
	// Dir holds the program and what the setup records about it.
	Dir = "/mnt/nv/soundtap/soloist"
	// BinDir is the unpacked program; there is room on flash for one build only.
	BinDir = Dir + "/bin"
	// Bin is the program.
	Bin = BinDir + "/soloist"
	// Home is Soloist's data directory (--data-dir), the same for setup and every start.
	Home = "/mnt/nv/spotify/soloist"
	// User runs Soloist, as it ran librespot.
	User = "spotify"
	// DownloadURL is Spotify's one address for the current 32-bit ARM build.
	DownloadURL = "https://soloist-builds.spotifycdn.com/soloist_release_arm32.tar.gz"
	// ExitExpired is Soloist's exit status once its build is 90 days old.
	ExitExpired = 10
)

// Hooks are soundtapd's side: they run the program.
type Hooks struct {
	// Restart stops Soloist and starts it with the program and key now in place; it does
	// nothing while either is missing.
	Restart func()
	// Stop stops Soloist, before its program is replaced or removed.
	Stop func()
	// Playing reports whether Spotify plays now: a newer build waits until it does not.
	Playing func() bool
	// Connected reports whether Soloist holds a Connect session, chosen in a Spotify app.
	// Nil counts as not connected.
	Connected func() bool
	// KeyRefused reports whether Spotify refused the key when Soloist logged in, until the
	// next Restart. Nil counts as not refused.
	KeyRefused func() bool
}

// The setup states GET /api/spotify/setup reports.
const (
	StateNoKey       = "noKey"       // no key stored
	StateDownloading = "downloading" // the program is on its way (Done of Total bytes)
	StateReady       = "ready"       // key and program in place: choose the speaker in a Spotify app
	StateConnected   = "connected"   // a Spotify app chose it
	StateFailed      = "failed"      // Reason says why
)

// Why a setup failed, for the app to say in the owner's language.
const (
	ReasonNetwork = "network" // Spotify's download could not be reached or broke off
	ReasonSpace   = "space"   // not enough room for the download or the program
	ReasonArchive = "archive" // the download is not the program
	ReasonProgram = "program" // the program does not start on this speaker
	ReasonKey     = "key"     // the program did not take the key
	ReasonRefused = "refused" // Spotify refused the key at login
	ReasonExpired = "expired" // the program is 90 days old and Spotify offers no newer one yet
)

// Status is the setup's state. It never carries the key.
type Status struct {
	State  string `json:"state"`
	Done   int64  `json:"done,omitempty"`   // bytes downloaded
	Total  int64  `json:"total,omitempty"`  // bytes to download
	Reason string `json:"reason,omitempty"` // with StateFailed
	Build  string `json:"build,omitempty"`  // the installed build, as --version names it
}

// Limits of the download and of the key.
const (
	maxArchive   = 64 << 20 // bytes; the 32-bit build is about 13 MB
	maxUnpacked  = 96 << 20 // bytes; unpacked, about 29 MB
	tmpMargin    = 4 << 20  // bytes left in /tmp after the download
	maxKey       = 4096
	checkEvery   = 24 * time.Hour
	retryEvery   = time.Hour
	playingRetry = 10 * time.Minute
	firstCheck   = 2 * time.Minute
	runTimeout   = 30 * time.Second
	busyTries    = 5
	busyWait     = 100 * time.Millisecond
	keyFileMode  = 0o600
	binMode      = 0o755
)

// keyRE is what Soloist takes as a key: printable ASCII characters, no space; maxKey bounds the length.
var keyRE = regexp.MustCompile(`^[\x21-\x7e]+$`)

// versionRE finds the build number and date in soloist --version's line, such as
// "soloist 2.1.1.31 build 1798826474 (20270101) ...".
var versionRE = regexp.MustCompile(`^soloist (\S+) build (\d+) \((\d{8})\)`)

var (
	// ErrKey is a key Soloist would not take.
	ErrKey = errors.New("a Soloist key is 1 to 4096 printable characters without spaces")
	// errFailed is a setup step that failed; its reason is in Status.
	errFailed = errors.New("soloist setup failed")
)

// Setup keeps the key and the program in place. The zero value is not usable: New.
type Setup struct {
	Hooks Hooks
	// HTTP fetches the program over verified TLS.
	HTTP *http.Client
	// URL is DownloadURL; a test points it at its own server.
	URL string
	// Dir, BinDir and Home are the package's paths; a test puts them in a temporary tree.
	Dir, BinDir, Home string
	// TmpDir takes the download before it is unpacked: RAM on the speaker.
	TmpDir string
	// AsUser makes a command run as User; nil runs it as soundtapd.
	AsUser func(*exec.Cmd) error
	// Free is the room left on the file system of a path.
	Free func(path string) (int64, error)
	Log  *slog.Logger

	kick chan struct{}

	work sync.Mutex // one change of key or program at a time

	mu         sync.Mutex
	status     Status // the downloading and failed states; the others are derived
	expired    bool   // the installed build is too old to run
	installing bool   // a first program is going in: not there until it has the key
}

// record is what the setup keeps about the installed build, beside it.
type record struct {
	ETag   string `json:"etag,omitempty"`
	Build  string `json:"build,omitempty"`  // --version's line
	Number int64  `json:"number,omitempty"` // its build number
}

// New is the setup of the speaker's Soloist, with the hooks filled in by soundtapd.
func New(hooks Hooks, client *http.Client, asUser func(*exec.Cmd) error, log *slog.Logger) *Setup {
	return &Setup{
		Hooks: hooks, HTTP: client, URL: DownloadURL, Dir: Dir, BinDir: BinDir, Home: Home,
		TmpDir: os.TempDir(), AsUser: asUser, Free: freeSpace, Log: log,
		kick: make(chan struct{}, 1), work: sync.Mutex{}, mu: sync.Mutex{},
		status: Status{State: "", Done: 0, Total: 0, Reason: "", Build: ""}, expired: false, installing: false,
	}
}

// Status reports the setup's state.
func (s *Setup) Status() Status {
	s.mu.Lock()
	status, installing := s.status, s.installing
	s.mu.Unlock()

	var rec record

	_ = atomicjson.Load(s.recordPath(), &rec)
	status.Build = rec.Build

	// A failed update leaves the installed program running: it shows only when the speaker
	// has no program it can run, or the program did not take the key. A running update
	// shows as progress beside the state.
	installed := exists(s.bin()) && !installing
	failed := status.State == StateFailed && (!installed || s.isExpired() || status.Reason == ReasonKey)

	if !failed {
		status.Reason = ""
	}

	switch {
	case !exists(s.keyPath()):
		status = Status{State: StateNoKey, Done: 0, Total: 0, Reason: "", Build: status.Build}
	case failed:
	case !installed:
		status.State = StateDownloading // queued until the loop starts it
	case s.Hooks.KeyRefused != nil && s.Hooks.KeyRefused():
		status.State, status.Reason = StateFailed, ReasonRefused
	case s.Hooks.Connected != nil && s.Hooks.Connected():
		status.State = StateConnected
	default:
		status.State = StateReady
	}

	return status
}

// SetKey stores key, hands it to the program once it is there and starts Soloist with it.
// The program is downloaded first when it is missing.
func (s *Setup) SetKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if len(key) > maxKey || !keyRE.MatchString(key) {
		return ErrKey
	}

	err := os.MkdirAll(s.Dir, binMode)
	if err == nil {
		err = atomicjson.WriteFile(s.keyPath(), []byte(key+"\n"), keyFileMode)
	}

	if err != nil {
		return fmt.Errorf("store the Soloist key: %w", err)
	}

	if !exists(s.bin()) {
		s.Kick() // the install hands the program this key

		return nil
	}

	s.work.Lock()
	defer s.work.Unlock()

	err = s.applyKey(ctx)
	if err != nil {
		return err
	}

	s.setStatus(Status{State: "", Done: 0, Total: 0, Reason: "", Build: ""})
	s.Hooks.Restart()

	return nil
}

// Remove stops Soloist and removes the key, its session and the program.
func (s *Setup) Remove(ctx context.Context) error {
	s.work.Lock()
	defer s.work.Unlock()

	s.Hooks.Stop()

	errs := make([]error, 0, 2) //nolint:mnd // the two trees
	errs = append(errs, os.RemoveAll(s.Dir))

	// Home is Spotify's user's: only that user may empty it.
	cmd := exec.CommandContext(ctx, "rm", "-rf", s.Home)

	err := s.asUser(cmd)
	if err == nil {
		err = cmd.Run()
	}

	errs = append(errs, err)

	s.mu.Lock()
	s.expired = false
	s.mu.Unlock()
	s.setStatus(Status{State: "", Done: 0, Total: 0, Reason: "", Build: ""})

	err = errors.Join(errs...)
	if err != nil {
		return fmt.Errorf("remove Soloist: %w", err)
	}

	return nil
}

// Expired is soundtapd's word that Soloist exited with ExitExpired: a newer build is fetched
// at once, and Soloist starts again once it is in place.
func (s *Setup) Expired() {
	s.mu.Lock()
	s.expired = true
	s.mu.Unlock()
	s.Kick()
}

// Kick asks the loop to look for the program now.
func (s *Setup) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Run keeps the program in place and up to date until ctx ends: at start when a key is
// stored and the program is missing, about once a day for a newer build, and at once on
// Kick. A failed attempt is tried again after retryEvery. Call in a goroutine.
func (s *Setup) Run(ctx context.Context) {
	wait := firstCheck
	if exists(s.keyPath()) && !exists(s.bin()) {
		wait = 0
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.kick:
		}

		timer.Reset(s.check(ctx))
	}
}

// check installs a newer build when one is due and returns when to look again.
func (s *Setup) check(ctx context.Context) time.Duration {
	if !exists(s.keyPath()) {
		return checkEvery
	}

	expired := s.isExpired()

	if exists(s.bin()) && !expired && s.Hooks.Playing != nil && s.Hooks.Playing() {
		return playingRetry
	}

	err := s.install(ctx)
	if err != nil {
		s.Log.Warn("soloist: no new build", "err", err)

		return retryEvery
	}

	return checkEvery
}

// install fetches Spotify's build, unless it is the one installed and that one may run, checks
// it whole, and swaps it in: Stop, the old program out, the new one unpacked, its version
// checked, the key handed to it, Restart. A power cut in between leaves no program, which
// the next start downloads again.
func (s *Setup) install(ctx context.Context) error {
	s.work.Lock()
	defer s.work.Unlock()

	s.setInstalling(!exists(s.bin()))
	defer s.setInstalling(false)

	var rec record

	_ = atomicjson.Load(s.recordPath(), &rec)

	have, stale := rec.ETag, ""
	if s.isExpired() {
		have, stale = "", rec.ETag
	}

	if !exists(s.bin()) {
		have = ""
	}

	archive, fresh, err := s.download(ctx, have, stale)
	if err != nil || archive == "" {
		return err
	}

	defer os.Remove(archive)

	size, err := checkArchive(archive)
	if err != nil {
		return s.fail(ReasonArchive, err)
	}

	err = s.roomFor(size)
	if err != nil {
		return err
	}

	s.Hooks.Stop()
	_ = os.Remove(s.recordPath()) // it names the build about to go

	err = unpack(archive, s.BinDir)
	if err != nil {
		return s.fail(ReasonSpace, err)
	}

	line, number, err := s.version(ctx)
	if err != nil {
		return s.fail(ReasonProgram, err)
	}

	fresh.Build, fresh.Number = line, number

	err = atomicjson.Write(s.recordPath(), fresh, keyFileMode)
	if err != nil {
		s.Log.Warn("soloist: build record", "err", err)
	}

	if s.isExpired() && number <= rec.Number {
		// Spotify offers no newer build yet: starting this one again only exits again.
		return s.fail(ReasonExpired, fmt.Errorf("%w: %s is still the newest", errFailed, line))
	}

	err = s.applyKey(ctx)
	if err != nil {
		return err
	}

	s.setStatus(Status{State: "", Done: 0, Total: 0, Reason: "", Build: ""})
	s.mu.Lock()
	s.expired = false
	s.mu.Unlock()
	s.Log.Info("soloist: build installed", "build", line)
	s.Hooks.Restart()
	s.setInstalling(false) // ready only once Soloist starts with it

	return nil
}

// keyPath is the setup's copy of the key, for a program downloaded again; web's redactor
// masks it by this name.
func (s *Setup) keyPath() string    { return filepath.Join(s.Dir, "api-key") }
func (s *Setup) recordPath() string { return filepath.Join(s.Dir, "build.json") }
func (s *Setup) bin() string        { return filepath.Join(s.BinDir, "soloist") }

func (s *Setup) isExpired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.expired
}

// download fetches the build into TmpDir and returns its path, "" when Spotify's copy is
// the one tagged have, and what to record about it. A copy tagged stale is the expired
// build: no use fetching it.
func (s *Setup) download(ctx context.Context, have, stale string) (string, record, error) {
	fresh := record{ETag: "", Build: "", Number: 0}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, http.NoBody)
	if err != nil {
		return "", fresh, fmt.Errorf("soloist download: %w", err)
	}

	if have != "" {
		req.Header.Set("If-None-Match", have)
	}

	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", fresh, s.fail(ReasonNetwork, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotModified:
		return "", fresh, nil
	case resp.StatusCode != http.StatusOK:
		return "", fresh, s.fail(ReasonNetwork, fmt.Errorf("%w: HTTP %d", errFailed, resp.StatusCode))
	case resp.ContentLength <= 0 || resp.ContentLength > maxArchive:
		return "", fresh, s.fail(ReasonArchive, fmt.Errorf("%w: %d bytes", errFailed, resp.ContentLength))
	default:
	}

	if stale != "" && resp.Header.Get("ETag") == stale {
		return "", fresh, s.fail(ReasonExpired, fmt.Errorf("%w: Spotify offers the expired build", errFailed))
	}

	free, err := s.Free(s.TmpDir)
	if err != nil || free < resp.ContentLength+tmpMargin {
		return "", fresh, s.fail(ReasonSpace, fmt.Errorf("%w: %d bytes free in %s", errFailed, free, s.TmpDir))
	}

	fresh.ETag = resp.Header.Get("ETag")

	path, err := s.save(resp.Body, resp.ContentLength)
	if err != nil {
		return "", fresh, s.fail(ReasonNetwork, err)
	}

	return path, fresh, nil
}

// save writes body, total bytes long, to a file in TmpDir, with its progress in Status.
func (s *Setup) save(body io.Reader, total int64) (string, error) {
	file, err := os.CreateTemp(s.TmpDir, "soloist-*.tar.gz")
	if err != nil {
		return "", fmt.Errorf("soloist download: %w", err)
	}

	progress := &counter{setup: s, total: total, done: 0}
	s.setStatus(Status{State: StateDownloading, Done: 0, Total: total, Reason: "", Build: ""})

	n, err := io.Copy(file, io.TeeReader(io.LimitReader(body, total+1), progress))

	closeErr := file.Close()

	if err == nil && n != total {
		err = fmt.Errorf("%w: %d of %d bytes", errFailed, n, total)
	}

	if err == nil {
		err = closeErr
	}

	if err != nil {
		_ = os.Remove(file.Name())

		return "", fmt.Errorf("soloist download: %w", err)
	}

	return file.Name(), nil
}

// counter shows the download's progress in Status.
type counter struct {
	setup       *Setup
	total, done int64
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	c.setup.setStatus(Status{State: StateDownloading, Done: c.done, Total: c.total, Reason: "", Build: ""})

	return len(p), nil
}

// roomFor checks that size bytes unpacked fit where the program goes, counting the room
// the old program frees.
func (s *Setup) roomFor(size int64) error {
	err := os.MkdirAll(s.BinDir, binMode)
	if err != nil {
		return s.fail(ReasonSpace, err)
	}

	free, err := s.Free(s.BinDir)
	if err != nil {
		return s.fail(ReasonSpace, err)
	}

	if free+dirSize(s.BinDir) < size {
		return s.fail(ReasonSpace, fmt.Errorf("%w: %d bytes to unpack, %d free", errFailed, size, free))
	}

	return nil
}

// version runs the program's --version and returns its line and build number.
func (s *Setup) version(ctx context.Context) (string, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()

	out, err := started(ctx, func() (*exec.Cmd, error) {
		return exec.CommandContext(ctx, s.bin(), "--version"), nil
	}, (*exec.Cmd).Output)
	if err != nil {
		return "", 0, fmt.Errorf("soloist --version: %w", err)
	}

	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")

	match := versionRE.FindStringSubmatch(line)
	if match == nil {
		return "", 0, fmt.Errorf("%w: soloist --version said %q", errFailed, line)
	}

	number, err := strconv.ParseInt(match[2], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("soloist --version: %w", err)
	}

	return line, number, nil
}

// applyKey hands the stored key to the program (setup-api-key, on stdin: never on a command
// line, where the process list shows it), as Spotify's user, into Home.
func (s *Setup) applyKey(ctx context.Context) error {
	key, err := os.ReadFile(s.keyPath())
	if err != nil {
		return s.fail(ReasonKey, err)
	}

	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()

	out, err := started(ctx, func() (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, s.bin(), "setup-api-key", "--data-dir", s.Home)
		cmd.Stdin = strings.NewReader(strings.TrimSpace(string(key)) + "\n")

		return cmd, s.asUser(cmd)
	}, (*exec.Cmd).CombinedOutput)
	if err != nil {
		return s.fail(ReasonKey, fmt.Errorf("soloist setup-api-key: %w: %s", err, firstLine(out)))
	}

	return nil
}

// started runs the command newCmd makes with run. A fork elsewhere in soundtapd can hold the
// program just unpacked open for a moment after it was written (ETXTBSY, golang/go#22315):
// then it waits and starts a new command, a few times.
func started(
	ctx context.Context, newCmd func() (*exec.Cmd, error), run func(*exec.Cmd) ([]byte, error),
) ([]byte, error) {
	for try := 1; ; try++ {
		cmd, err := newCmd()
		if err != nil {
			return nil, err
		}

		out, err := run(cmd)
		if !errors.Is(err, syscall.ETXTBSY) || try == busyTries {
			return out, err
		}

		select {
		case <-ctx.Done():
			return out, err
		case <-time.After(busyWait):
		}
	}
}

// fail records reason for Status and returns err with it.
func (s *Setup) fail(reason string, err error) error {
	s.setStatus(Status{State: StateFailed, Done: 0, Total: 0, Reason: reason, Build: ""})

	return fmt.Errorf("soloist %s: %w", reason, err)
}

func (s *Setup) asUser(cmd *exec.Cmd) error {
	if s.AsUser == nil {
		return nil
	}

	return s.AsUser(cmd)
}

func (s *Setup) setInstalling(installing bool) {
	s.mu.Lock()
	s.installing = installing
	s.mu.Unlock()
}

func (s *Setup) setStatus(status Status) {
	s.mu.Lock()
	s.status = status
	s.mu.Unlock()
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

// dirSize is the bytes of the regular files in and below dir.
func dirSize(dir string) int64 {
	var size int64

	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			info, infoErr := entry.Info()
			if infoErr == nil {
				size += info.Size()
			}
		}

		return nil
	})

	return size
}

// firstLine is the first line of out, for a log without the program's whole output.
func firstLine(out []byte) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")

	return line
}
