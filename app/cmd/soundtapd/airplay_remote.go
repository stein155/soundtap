// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/sysbus"
	"github.com/stein155/soundtap/app/internal/upnp"
)

// The speaker's keys and remote steer an AirPlay sender the way stock does: through the
// sender's DACP remote-control service. shairport-sync passes on the sender's DACP id
// (daid) and the token it accepts (acre); the sender announces the service over mDNS as
// iTunes_Ctrl_<id>. Not every app on the phone honours every command.

var (
	errNoAirPlayRemote = errors.New("the AirPlay sender offers no remote control")
	errDACPRefused     = errors.New("the AirPlay sender refused the command")
)

type dacpRemote struct {
	mu        sync.Mutex
	id, token string
}

// note keeps a daid or acre item from the metadata pipe.
func (d *dacpRemote) note(code, value string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if code == "daid" {
		d.id = value
	} else {
		d.token = value
	}
}

// get returns the sender's DACP id and token.
func (d *dacpRemote) get() (string, string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.id, d.token
}

// dacpCommand is the DACP verb for a transport key.
func dacpCommand(arg string) (string, bool) {
	switch arg {
	case argNext:
		return "nextitem", true
	case argPrev:
		return "previtem", true
	case "pause", "play": // the DACP verbs are the keys' own names
		return arg, true
	default:
		return "", false
	}
}

// airplayKey sends a transport key to the sender that plays.
func airplayKey(ctx context.Context, remote *dacpRemote, arg string) error {
	cmd, ok := dacpCommand(arg)

	id, token := remote.get()
	if !ok || id == "" || token == "" {
		return errNoAirPlayRemote
	}

	addr, err := mdns.ResolveService(ctx, sysbus.Address, "iTunes_Ctrl_"+id, "_dacp._tcp")
	if err != nil {
		return fmt.Errorf("%w: resolve DACP: %w", errNoAirPlayRemote, err)
	}

	return sendDACP(ctx, addr, cmd, token)
}

// dacpClient keeps a key press to the sender under the media URL rule (ADR 0041): the
// address comes from whoever announces the service over mDNS, and the reply may redirect,
// so without it any AirPlay sender on the LAN could aim the speaker's GETs at its own
// loopback services.
var dacpClient = upnp.MediaClient(transportCommandTimeout) //nolint:gochecknoglobals // built once

// sendDACP sends one DACP command to the remote-control service at addr.
func sendDACP(ctx context.Context, addr, cmd, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/ctrl-int/1/"+cmd, http.NoBody)
	if err != nil {
		return fmt.Errorf("DACP %s request: %w", cmd, err)
	}

	req.Header.Set("Active-Remote", token)

	resp, err := dacpClient.Do(req)
	if err != nil {
		return fmt.Errorf("DACP %s: %w", cmd, err)
	}

	_ = resp.Body.Close()
	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%w: DACP %s: %s", errDACPRefused, cmd, resp.Status)
	}

	return nil
}
