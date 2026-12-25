// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mdns

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/sysbus"
)

// Instance is one instance of a service that is not a speaker's own, such as an AirPlay
// receiver of another maker.
type Instance struct {
	Name string
	Addr netip.AddrPort
	TXT  map[string]string
}

// The limits of one Scan: how long avahi gets to list what it knows, and how many instances
// are resolved. Any host can announce names; more than this is no household.
const (
	scanListWait = 2 * time.Second
	scanMax      = 32
)

// Scan lists the IPv4 instances of serviceType that avahi finds on the home network, through
// the bus at addr. It is one look: a browser that lives for this call only, and one resolve
// per instance. The peers of a speaker have a browser that stays (browse); a kind of device
// that is only looked for while somebody has the list open does not need one.
func Scan(ctx context.Context, addr, serviceType string) ([]Instance, error) {
	conn, err := sysbus.DialQueue(ctx, addr, callWait, browseQueue)
	if err != nil {
		return nil, fmt.Errorf("mdns: %w", err)
	}
	defer func() { _ = conn.Close() }() // avahi frees the browser with the connection

	// Before the browser exists: avahi may report instances before the call returns.
	err = watchAvahi(ctx, conn, avahiBrowser)
	if err != nil {
		return nil, err
	}

	var path dbus.ObjectPath

	err = call(ctx, conn, "/", avahiServer, "ServiceBrowserNew", ifaceAny, protoIPv4, serviceType, anyDomain, noFlags).
		Store(&path)
	if err != nil {
		return nil, fmt.Errorf("mdns: new service browser: %w", err)
	}

	keys := listed(ctx, conn, path)
	found := make([]Instance, 0, len(keys))

	for _, key := range keys {
		res, err := resolveInstance(ctx, conn, key.iface, key.name, serviceType)
		if err != nil {
			continue
		}

		if ip, ok := netip.AddrFromSlice(res.ip); ok {
			found = append(found, Instance{Name: key.name, Addr: netip.AddrPortFrom(ip, res.port), TXT: res.txt})
		}
	}

	return found, nil
}

// listed collects what the browser at path reports until it has said all it knows, the wait
// is over or ctx ends: each name once, whatever the number of interfaces it is seen on.
func listed(ctx context.Context, conn *sysbus.Conn, path dbus.ObjectPath) []instanceKey {
	wait := time.NewTimer(scanListWait)
	defer wait.Stop()

	var keys []instanceKey

	seen := map[string]bool{}

	for len(keys) < scanMax {
		select {
		case <-ctx.Done():
			return keys
		case <-conn.Done():
			return keys
		case <-wait.C:
			return keys
		case sig := <-conn.Signals():
			if avahiLeft(sig) || sig.Path == path && sig.Name != avahiBrowser+".ItemNew" &&
				sig.Name != avahiBrowser+".CacheExhausted" {
				return keys // AllForNow or Failure
			}

			if key, ok := item(sig); ok && sig.Path == path && sig.Name == avahiBrowser+".ItemNew" && !seen[key.name] {
				seen[key.name] = true

				keys = append(keys, key)
			}
		}
	}

	return keys
}
