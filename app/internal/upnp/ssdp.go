// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package upnp

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

// Serve runs SSDP discovery until ctx ends: it answers M-SEARCH queries for our device
// and service types and periodically NOTIFYs ssdp:alive on the multicast group.
func (r *Renderer) Serve(ctx context.Context, log func(msg string, kv ...any)) {
	safego.Go("upnp.watchEvents", func() { r.watchEvents(ctx) })

	group, err := net.ResolveUDPAddr("udp4", ssdpAddr)
	if err != nil {
		log("ssdp resolve", "err", err)

		return
	}
	// Joining the group needs a route that covers it, which a speaker still waiting for
	// Wi-Fi (the ST20 at boot, any model on its setup AP) does not have yet: ENODEV. So the
	// join is retried until it works, or SSDP stays dead for the whole uptime.
	conn, err := r.listenSSDP(group)
	if err != nil {
		log("ssdp listen", "err", err)

		for err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(cmp.Or(r.listenRetry, ssdpListenRetry)):
			}

			conn, err = r.listenSSDP(group)
		}

		log("ssdp listening")
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetReadBuffer(ssdpReadBuffer)

	safego.Go("upnp.notifyLoop", func() { r.notifyLoop(ctx, group, log) })

	buf := make([]byte, ssdpDatagramMax)

	for ctx.Err() == nil {
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))

		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue // timeout tick or transient
		}

		msg := string(buf[:n])
		if !strings.HasPrefix(msg, "M-SEARCH") {
			continue
		}

		for _, tgt := range r.matchTargets(searchTarget(msg)) {
			_, _ = conn.WriteToUDP([]byte(r.searchResponse(ctx, tgt)), src)
		}
	}
}

func (r *Renderer) notifyLoop(ctx context.Context, group *net.UDPAddr, log func(msg string, kv ...any)) {
	// Unconnected, so each NOTIFY takes the source address the route gives it now. A
	// connected socket keeps the address it had at connect, and once a new lease or another
	// network takes that address away, every send to the group fails (ENETUNREACH): the
	// alives stopped until a restart, and controllers dropped the speaker after max-age.
	out, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		log("ssdp notify socket", "err", err)

		return
	}
	defer func() { _ = out.Close() }()

	send := func(msg []byte) error {
		_, err := out.WriteToUDP(msg, group)
		if err != nil {
			return fmt.Errorf("ssdp notify: %w", err)
		}

		return nil
	}
	alive := func(tgt string) string { return r.notifyAlive(ctx, tgt) }

	// Only a change is logged, so a network that stays down does not fill the log every tick.
	failing := false
	report := func(err error) {
		switch {
		case err != nil && !failing:
			log("ssdp notify failed", "err", err)
		case err == nil && failing:
			log("ssdp notify ok")
		default: // no change, nothing to say
		}

		failing = err != nil
	}

	ticker := time.NewTicker(notifyEvery)
	defer ticker.Stop()

	report(r.notifyAll(send, alive))

	for {
		select {
		case <-ctx.Done():
			// Controllers drop the renderer now rather than when max-age runs out.
			_ = r.notifyAll(send, r.notifyByebye)

			return
		case <-ticker.C:
			report(r.notifyAll(send, alive))
		}
	}
}

// notifyAll sends one NOTIFY per advertised target and returns the first send error.
func (r *Renderer) notifyAll(send func([]byte) error, notify func(target string) string) error {
	var first error

	for _, tgt := range r.allTargets() {
		err := send([]byte(notify(tgt)))
		if err != nil && first == nil {
			first = err
		}
	}

	return first
}

// SetName changes the friendlyName desc.xml serves and tells the LAN: controllers cache the
// description, so a Reannounce makes them drop it and fetch it again. The new name is live in
// desc.xml even when the announce fails, which the error reports.
func (r *Renderer) SetName(ctx context.Context, name string) error {
	r.mu.Lock()
	same := r.Name == name
	r.Name = name
	r.mu.Unlock()

	if same {
		return nil // a restore re-applies the name it has: no need to make controllers drop it
	}

	return r.Reannounce(ctx)
}

// Reannounce withdraws the device and announces it again, from the address the speaker has
// now, so controllers drop what they cached (the description, LOCATION) and fetch it again.
func (r *Renderer) Reannounce(ctx context.Context) error {
	// Connected is fine for one round: the source address it fixes is the current one.
	out, err := (&net.Dialer{}).DialContext(ctx, "udp4", ssdpAddr)
	if err != nil {
		return fmt.Errorf("ssdp reannounce: %w", err)
	}
	defer func() { _ = out.Close() }()

	return r.announceRound(ctx, func(msg []byte) error {
		_, err := out.Write(msg)
		if err != nil {
			return fmt.Errorf("ssdp reannounce: %w", err)
		}

		return nil
	})
}

// announceRound sends byebye for every target, then alive for every target, and returns
// the first send error.
func (r *Renderer) announceRound(ctx context.Context, send func([]byte) error) error {
	bye := r.notifyAll(send, r.notifyByebye)
	alive := r.notifyAll(send, func(tgt string) string { return r.notifyAlive(ctx, tgt) })

	if bye != nil {
		return bye
	}

	return alive
}

// allTargets are the NT/ST values we advertise (root device, our uuid, device + services).
func (r *Renderer) allTargets() []string {
	return []string{"upnp:rootdevice", r.UDN, rootDevice, avTransURN, renderURN, connMgrURN}
}

// matchTargets returns the advertised targets that satisfy an M-SEARCH ST.
func (r *Renderer) matchTargets(searched string) []string {
	if searched == "ssdp:all" {
		return r.allTargets()
	}

	for _, t := range r.allTargets() {
		if t == searched {
			return []string{t}
		}
	}

	return nil
}

func (r *Renderer) usn(target string) string {
	if target == r.UDN {
		return r.UDN
	}

	return r.UDN + "::" + target
}

func (r *Renderer) searchResponse(ctx context.Context, target string) string {
	return "HTTP/1.1 200 OK\r\n" +
		"CACHE-CONTROL: max-age=1800\r\n" +
		"EXT:\r\n" +
		"LOCATION: " + r.location(ctx) + "\r\n" +
		"SERVER: soundtap/1 UPnP/1.0 MediaRenderer/1\r\n" +
		"ST: " + target + "\r\n" +
		"USN: " + r.usn(target) + "\r\n\r\n"
}

func (r *Renderer) notifyAlive(ctx context.Context, target string) string {
	return "NOTIFY * HTTP/1.1\r\n" +
		"HOST: " + ssdpAddr + "\r\n" +
		"CACHE-CONTROL: max-age=1800\r\n" +
		"LOCATION: " + r.location(ctx) + "\r\n" +
		"NT: " + target + "\r\n" +
		"NTS: ssdp:alive\r\n" +
		"SERVER: soundtap/1 UPnP/1.0 MediaRenderer/1\r\n" +
		"USN: " + r.usn(target) + "\r\n\r\n"
}

func (r *Renderer) notifyByebye(target string) string {
	return "NOTIFY * HTTP/1.1\r\n" +
		"HOST: " + ssdpAddr + "\r\n" +
		"NT: " + target + "\r\n" +
		"NTS: ssdp:byebye\r\n" +
		"USN: " + r.usn(target) + "\r\n\r\n"
}

// ssdpListenRetry is how long Serve waits between tries to join the SSDP group.
const ssdpListenRetry = 5 * time.Second

// listenSSDP joins the SSDP group: net.ListenMulticastUDP, or the test's stand-in.
func (r *Renderer) listenSSDP(group *net.UDPAddr) (*net.UDPConn, error) {
	if r.listen != nil {
		return r.listen("udp4", nil, group)
	}

	return net.ListenMulticastUDP("udp4", nil, group) //nolint:wrapcheck // Serve logs it as "ssdp listen"
}

const (
	// ssdpReadBuffer is the socket receive buffer asked for the SSDP group.
	ssdpReadBuffer = 1 << 16
	// ssdpDatagramMax is the largest M-SEARCH datagram read; a longer one is cut off.
	ssdpDatagramMax = 2048
	// notifyEvery is how often ssdp:alive goes out, well inside the max-age of 1800 s.
	notifyEvery = 30 * time.Second
)
