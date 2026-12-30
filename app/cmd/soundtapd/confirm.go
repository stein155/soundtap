// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/web"
)

// confirmTokenPath holds the one-time token that stands in for the hold on the speaker. It
// is root-only, so reading it takes root ssh, which production does not have.
const confirmTokenPath = "/run/soundtap/confirm-token" //nolint:gosec // G101: a path, not a credential

// confirmHold is how long a key on the speaker is held to confirm a waiting request. A
// tap is what a hand does by accident or out of habit, turning a speaker down or picking
// a preset; two seconds of one key is meant. The confirming key does nothing else, so
// holdToStore being shorter cannot store a preset on the way.
const confirmHold = 2 * time.Second

// confirmLead is how long before a request began a key may have gone down and still be
// taken as the hold for it (buttonHandler.adopt). Hands are quicker than the speaker: a key
// pressed just before the page asked would otherwise go the ordinary way, and the request
// time out under a key held all along. A key down longer than this has run its
// own hold (stored a preset, picked Bluetooth, opened pairing) and stays what it was, and a
// release the polled keypad lost cannot confirm a request with nobody at the speaker.
const confirmLead = holdToStore

// The confirm token's size and modes: its directory is the daemon's /run tree, the token
// itself root-only.
const (
	confirmTokenBytes   = 16
	confirmTokenDirMode = 0o755
	confirmTokenMode    = 0o600
)

// confirmResultShown is how long the display says a request was or was not confirmed.
const confirmResultShown = 2 * time.Second

// The states of the confirmation lane (deviceConfirm.state).
const (
	confirmWaiting   = "waiting"
	confirmConfirmed = "confirmed"
	confirmExpired   = "expired"
)

// confirmWaiter is the one request that waits for the hold.
type confirmWaiter struct {
	gen   uint64     // which request this is; a hold confirms only the one it began under
	what  string     // its method and path, for the page (state)
	start time.Time  // when it began waiting; a key already down is held confirmHold from here
	done  chan error // buffered: nil when held, web.ErrConfirmSuperseded when replaced
}

// deviceConfirm is the speaker half of the hold confirmation: a dangerous API request waits
// here until a key on the speaker's own panel is held for confirmHold (buttonHandler).
//
// One request waits at a time, and a newer one replaces it: the older gets
// web.ErrConfirmSuperseded. Refusing the newer one instead let a host on the network that
// repeats a request keep the lane, and with it the owner's own request, shut for good.
// Replacing needs no rate limit on top: a flood only replaces itself, the owner's newest
// request still takes the lane, and the panel names what a hold would confirm.
type deviceConfirm struct {
	mu     sync.Mutex
	wait   *confirmWaiter // non-nil while a request waits
	last   string         // how the latest wait ended, for the page (state)
	ended  time.Time      // when the latest wait ended (endedAt)
	gen    uint64
	token  string
	window time.Duration
	show   func(text string, d time.Duration) // the ST20 display; nil elsewhere
	prompt string                             // what the display asks for while a request waits
	log    *slog.Logger
	// downs are the handlers with a key down that could confirm (buttonHandler.trackDown),
	// told when a request begins so that key can become its hold.
	downs map[*buttonHandler]struct{}
	// pending is set while a request waits for the hold, so the lamps can ask for one.
	pending atomic.Bool
	// tokenPath is where rotate writes the token (c.tokenPath).
	tokenPath string
}

// newDeviceConfirm is a confirmation lane whose requests wait window for the hold, with
// its token at tokenPath. The speaker has one (confirmTokenPath, web.ConfirmWindow).
func newDeviceConfirm(tokenPath string, window time.Duration) *deviceConfirm {
	return &deviceConfirm{
		window:    window,
		tokenPath: tokenPath,
	}
}

// rotate writes a fresh token. A failed write leaves no usable token, only the hold.
func (c *deviceConfirm) rotate() {
	token := make([]byte, confirmTokenBytes)
	_, _ = rand.Read(token) // crypto/rand.Read never returns an error; it aborts the process instead

	c.token = hex.EncodeToString(token)

	err := os.MkdirAll(filepath.Dir(c.tokenPath), confirmTokenDirMode)
	if err == nil {
		err = os.WriteFile(c.tokenPath, []byte(c.token+"\n"), confirmTokenMode)
		if err == nil {
			return
		}
	}

	c.token = ""
	if c.log != nil {
		c.log.Warn("confirm token not written; only a hold on the speaker confirms", "path", c.tokenPath)
	}
}

// confirmPrompt is what the ST20 panel asks while a request waits, so whoever holds a key
// sees what it confirms: a question the panel shows under CONFIRM, over "Hold a button"
// (panel.SayScreen). what is the request's method and path.
func confirmPrompt(what string) string {
	switch what {
	case "POST /api/factory-reset":
		return "Reset?"
	case "POST /api/reboot", "POST /api/trial/back":
		return "Restart?"
	case "POST /api/wifi":
		return "Change Wi-Fi?"
	case "POST /api/setup":
		return "Setup mode?"
	case "POST /api/bluetooth/clear", "POST /api/bluetooth/forget":
		return "Unpair?"
	case "POST /api/firmware", "POST /api/core-update":
		return "Install?"
	}

	// Pairing an API client asks the generic question: the panel has no room to say which
	// app, and the owner started the pairing from that app a moment ago.
	if strings.HasPrefix(what, "DELETE /api/pair/") {
		return "Unpair?"
	}

	// Turning crash reports on lets the home network read traces and log lines.
	if strings.HasPrefix(what, "GET /api/debug") || what == "POST /api/crash-report/enable" {
		return "Share logs?"
	}

	return "Continue?"
}

func (c *deviceConfirm) confirm(ctx context.Context, what, token string) error {
	c.mu.Lock()
	// The token is root on the speaker already: it confirms at once and leaves a waiting
	// request alone.
	if token != "" && c.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(c.token)) == 1 {
		c.rotate()
		c.mu.Unlock()
		c.log.Info("confirmed by token", "action", what)

		return nil
	}

	if c.wait != nil {
		c.wait.done <- web.ErrConfirmSuperseded
	}

	c.gen++
	waiter := &confirmWaiter{gen: c.gen, start: time.Now(), done: make(chan error, 1), what: what}
	c.wait = waiter
	c.prompt = confirmPrompt(what)

	c.pending.Store(true)

	held := make([]*buttonHandler, 0, len(c.downs))
	for handler := range c.downs {
		held = append(held, handler)
	}
	c.mu.Unlock()
	c.log.Info("waiting for a hold on the speaker", "action", what)
	c.display(c.prompt, c.window)
	// Outside c.mu: a handler takes its own locks and then asks c again. A key that goes
	// down after the snapshot finds the request waiting itself (confirmPressed, trackDown).
	for _, handler := range held {
		handler.adoptHeld(waiter.gen, waiter.start)
	}

	timer := time.NewTimer(c.window)
	defer timer.Stop()

	var err error

	answered := false

	select {
	case err = <-waiter.done:
		answered = true
	case <-timer.C:
		err = web.ErrNotConfirmed
	case <-ctx.Done():
		err = ctx.Err()
	}

	c.mu.Lock()
	if c.wait == waiter {
		c.wait = nil
		c.last = ""
		c.ended = time.Now()

		if errors.Is(err, web.ErrNotConfirmed) {
			c.last = confirmExpired
		}

		c.pending.Store(false)
	} else if !answered {
		// A hold or a newer request answered as this one gave up: that answer stands,
		// unless the caller has gone, when a hold confirmed nothing it will see.
		err2 := <-waiter.done
		if err2 != nil || ctx.Err() == nil {
			err = err2
		}
	}
	c.mu.Unlock()

	c.report(what, err)

	return err
}

// report logs and shows how the request what ended.
func (c *deviceConfirm) report(what string, err error) {
	switch {
	case err == nil:
		c.log.Info("confirmed on the speaker", "action", what)
		c.display("Confirmed", confirmResultShown)
	case errors.Is(err, web.ErrConfirmSuperseded):
		// The newer request's prompt is on the panel now.
		c.log.Info("replaced by a newer request", "action", what)
	case errors.Is(err, web.ErrNotConfirmed):
		c.log.Info("not confirmed in time", "action", what)
		c.display("Not confirmed", confirmResultShown)
	default: // the caller went away; nothing to show
	}
}

func (c *deviceConfirm) display(text string, d time.Duration) {
	if c.show != nil {
		c.show(text, d)
	}
}

// waiting returns the waiting request's generation, or 0 when none waits. A hold that
// starts now confirms that request and no later one.
func (c *deviceConfirm) waiting() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.wait == nil {
		return 0
	}

	return c.wait.gen
}

// endedAt is when the latest wait ended, confirmed or not; zero before any.
func (c *deviceConfirm) endedAt() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.ended
}

// keyDown records that handler has a key down that could confirm, and returns the request
// that waits now, if any (gen 0 when none), and when it began.
func (c *deviceConfirm) keyDown(handler *buttonHandler) (uint64, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.downs == nil {
		c.downs = map[*buttonHandler]struct{}{}
	}

	c.downs[handler] = struct{}{}

	if c.wait == nil {
		return 0, time.Time{}
	}

	return c.wait.gen, c.wait.start
}

// keyUp records that handler has no such key down any more.
func (c *deviceConfirm) keyUp(handler *buttonHandler) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.downs, handler)
}

// held confirms the request of generation gen, if it still waits, and reports whether it
// did. A request that replaced it since is not confirmed by a hold begun before it.
func (c *deviceConfirm) held(gen uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.wait == nil || c.wait.gen != gen {
		return false
	}

	c.wait.done <- nil

	c.wait = nil
	c.last = confirmConfirmed
	c.ended = time.Now()

	c.pending.Store(false)

	return true
}

// state is where the confirmation lane stands, for GET /api/version: a request waits, or
// how the latest wait ended, and "" before any or when its caller went away. The page
// asks while its own request is open: that one answers only when the work is done. The
// second result is the waiting request's method and path, so a page tells its wait from another.
func (c *deviceConfirm) state() (string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.wait != nil {
		return confirmWaiting, c.wait.what
	}

	return c.last, ""
}

// remind asks again, after a press too short to confirm.
func (c *deviceConfirm) remind() {
	c.mu.Lock()
	prompt, waiting := c.prompt, c.wait != nil
	c.mu.Unlock()

	if waiting {
		c.display(prompt, c.window)
	}
}
