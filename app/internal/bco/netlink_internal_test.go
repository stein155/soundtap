// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// errRename is an ip that cannot rename the link.
var errRename = errors.New("RTNETLINK answers: Device or resource busy")

// fakeSysNet makes a /sys/class/net with netdev on a USB device of id vendor:product, and
// points sysNet at it.
func fakeSysNet(t *testing.T, netdev, vendor, product string) {
	t.Helper()

	root := t.TempDir()
	usb := filepath.Join(root, "devices", "usb1", "1-1")
	iface := filepath.Join(usb, "1-1:1.0")

	for _, err := range []error{
		os.MkdirAll(iface, 0o755),
		os.WriteFile(filepath.Join(usb, "idVendor"), []byte(vendor+"\n"), 0o644),
		os.WriteFile(filepath.Join(usb, "idProduct"), []byte(product+"\n"), 0o644),
		os.MkdirAll(filepath.Join(root, "class", "net", netdev), 0o755),
		os.Symlink(iface, filepath.Join(root, "class", "net", netdev, "device")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	sysNet = filepath.Join(root, "class", "net")
}

// restoreNetlink puts sysNet and runIP back.
func restoreNetlink(dir string, run func(context.Context, ...string) (string, error)) {
	sysNet, runIP = dir, run
}

// recordIP points runIP at a recorder; fail makes the calls that contain it fail.
func recordIP(t *testing.T, fail string) *[]string {
	t.Helper()

	var calls []string

	runIP = func(_ context.Context, args ...string) (string, error) {
		call := strings.Join(args, " ")
		calls = append(calls, call)

		if fail != "" && strings.Contains(call, fail) {
			return "", errRename
		}

		return "", nil
	}

	return &calls
}

// Level 2's link goes by bcoboot0 before it is addressed: the production filter accepts
// the bootloader's TFTP replies on that interface only.
func TestAddressLevel2NamesTheLinkForTheFilter(t *testing.T) { //nolint:paralleltest // it swaps sysNet and runIP
	defer restoreNetlink(sysNet, runIP)

	fakeSysNet(t, "eth1", "5432", "1235")
	calls := recordIP(t, "")

	err := addressLevel2(t.Context(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"link set eth1 down",
		"link set eth1 name bcoboot0",
		"link set bcoboot0 up",
		"addr add 192.168.1.101/24 dev bcoboot0",
	}
	if !slices.Equal(*calls, want) {
		t.Fatalf("ip calls %q, want %q", *calls, want)
	}
}

// A link that cannot be renamed keeps its own name and is still addressed: the TFTP
// replies are then filtered on a production image, and the flash falls back to XMODEM.
func TestAddressLevel2KeepsTheNameWhenTheRenameFails(t *testing.T) { //nolint:paralleltest // it swaps sysNet and runIP
	defer restoreNetlink(sysNet, runIP)

	fakeSysNet(t, "eth7", "5432", "1235")
	calls := recordIP(t, "name")

	var log strings.Builder

	err := addressLevel2(t.Context(), &log)
	if err != nil {
		t.Fatal(err)
	}

	if got := (*calls)[len(*calls)-1]; got != "addr add 192.168.1.101/24 dev eth7" {
		t.Fatalf("last ip call %q, want the address on eth7", got)
	}

	if !strings.Contains(log.String(), "could not name the level-2 link eth7") {
		t.Fatalf("log %q does not say the rename failed", log.String())
	}
}

// The app's own link is never taken for level 2's.
func TestAddressLevel2LeavesOtherLinksAlone(t *testing.T) { //nolint:paralleltest // it swaps sysNet and runIP
	defer restoreNetlink(sysNet, runIP)

	fakeSysNet(t, "bcolink0", "1209", "0001")
	calls := recordIP(t, "")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if addressLevel2(ctx, io.Discard) == nil || len(*calls) != 0 {
		t.Fatalf("level 2 found on the app's link: ip calls %q", *calls)
	}
}
