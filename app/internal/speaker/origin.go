// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speaker

import (
	"context"
	"net"
)

// Origin is what asked for a change of the speaker's state: "web", "upnp", "airplay",
// "spotify", "bluetooth", "lpm", ... and the client's address when there is one. The
// speaker logs it with every volume and mute change, so a jump nobody remembers can be
// traced. The address stays in the speaker's log and the support bundle its owner
// downloads from it; nothing sends it anywhere else.
type Origin struct {
	Name   string
	Client string // the client's address, "" for a local or internal origin
}

type originKey struct{}

// WithOrigin tags ctx with the origin of the changes made with it.
func WithOrigin(ctx context.Context, name, client string) context.Context {
	return context.WithValue(ctx, originKey{}, Origin{Name: name, Client: client})
}

// OriginOf returns the origin ctx was tagged with; its Name is "" when it was not.
func OriginOf(ctx context.Context) Origin {
	origin, _ := ctx.Value(originKey{}).(Origin)

	return origin
}

// ClientHost is a request's RemoteAddr without its port, for Origin.Client.
func ClientHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}

	return host
}
