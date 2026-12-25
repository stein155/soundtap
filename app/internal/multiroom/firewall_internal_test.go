// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

// errNft is an nft run that failed.
var errNft = errors.New("no nft")

func TestAllowFollowerPutsEachFamilyInItsOwnSet(t *testing.T) {
	t.Parallel()

	var got [][]string

	list := newAllowList(func(_ context.Context, args ...string) error {
		got = append(got, args)

		return errNft
	})
	// The speaker's own global IPv6 prefix: a follower on its link may have an address there.
	list.local = func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("2001:db8::/64")} }

	list.allow(context.Background(), "192.168.1.7:80")
	list.allow(context.Background(), "[fe80::1%wlan0]:51234")
	list.allow(context.Background(), "::ffff:192.168.1.9")
	list.allow(context.Background(), "2001:db8::7")

	want := [][]string{
		{"add", "element", "inet", "filter", "snap_followers", "{", "192.168.1.7", "timeout", "10m", "}"},
		{"add", "element", "inet", "filter", "snap_followers6", "{", "fe80::1", "timeout", "10m", "}"},
		{"add", "element", "inet", "filter", "snap_followers", "{", "192.168.1.9", "timeout", "10m", "}"},
		{"add", "element", "inet", "filter", "snap_followers6", "{", "2001:db8::7", "timeout", "10m", "}"},
	}
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("argv %v, want %v", got, want)
	}

	got = nil

	list.allow(context.Background(), "nonexistent.invalid")
	list.allow(context.Background(), "::1")
	list.allow(context.Background(), "ff02::fb")
	list.allow(context.Background(), "0.0.0.0")

	if got != nil {
		t.Fatalf("an unresolvable, loopback, multicast or unspecified address ran nft: %v", got)
	}
}

// An address outside the LAN never reaches the stream port's sets: not a public IPv4
// address, not a global IPv6 address outside the speaker's own prefixes, and not a name that
// resolves to one.
func TestAllowFollowerRefusesAddressesOutsideTheLAN(t *testing.T) {
	t.Parallel()

	var got [][]string

	list := newAllowList(func(_ context.Context, args ...string) error {
		got = append(got, args)

		return nil
	})
	list.local = func() []netip.Prefix {
		return []netip.Prefix{
			netip.MustParsePrefix("2001:db8::/64"), netip.MustParsePrefix("203.0.113.0/24"),
			netip.MustParsePrefix("::/0"), netip.MustParsePrefix("127.0.0.0/8"),
		}
	}

	for _, host := range []string{
		"8.8.8.8", "[2606:4700::1111]:1704", "2001:db8:1::7", "::ffff:1.1.1.1", "127.0.0.2",
	} {
		list.allow(context.Background(), host)
	}

	if got != nil {
		t.Fatalf("an address outside the LAN ran nft: %v", got)
	}
	// A public IPv4 LAN the speaker is on itself, and link-local IPv4.
	list.allow(context.Background(), "203.0.113.9")
	list.allow(context.Background(), "169.254.3.4")

	if len(got) != 2 || got[0][6] != "203.0.113.9" || got[1][6] != "169.254.3.4" {
		t.Fatalf("argv %v, want the follower on the speaker's own public subnet and the link-local one", got)
	}
}

// A repeated ask inside allowRefresh runs no nft; a failed run is retried.
func TestAllowFollowerRunsNftOncePerRefresh(t *testing.T) {
	t.Parallel()

	runs := 0
	fail := true
	list := newAllowList(func(context.Context, ...string) error {
		runs++

		if fail {
			return errNft
		}

		return nil
	})
	follower := "192.168.1.8"
	list.allow(context.Background(), follower)

	fail = false

	for range 50 {
		list.allow(context.Background(), follower)
	}

	if runs != 2 {
		t.Fatalf("nft ran %d times, want 2 (failed try, then one success)", runs)
	}
}

// While the speaker leads, its stream port and the control stand-in's are opened to the LAN
// for other Snapcast devices: one nft run per port and refresh, in the port set the filter
// accepts from the speaker's own subnets.
func TestOpenStreamPutsThePortInSnapOpen(t *testing.T) {
	t.Parallel()

	var got [][]string

	list := newAllowList(func(_ context.Context, args ...string) error {
		got = append(got, args)

		return nil
	})

	for range 5 {
		list.open(context.Background())
	}

	want := [][]string{
		{"add", "element", "inet", "filter", "snap_open", "{", "1704", "timeout", "10m", "}"},
		{"add", "element", "inet", "filter", "snap_open", "{", "1705", "timeout", "10m", "}"},
	}
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("argv %v, want %v", got, want)
	}
}
