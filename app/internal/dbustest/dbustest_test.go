// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package dbustest_test

import (
	"context"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/dbustest"
)

// godbus drops a call to a well-known name its connection has not yet learned from
// NameAcquired, so the bus sends that signal before it answers RequestName.
func TestRequestNameIsKnownWhenItReturns(t *testing.T) {
	t.Parallel()

	const name = "org.example.Service"

	bus := dbustest.New(t)
	for range 50 {
		conn := bus.Connect(t)

		_, err := conn.RequestName(name, 0)
		if err != nil {
			t.Fatal(err)
		}

		if !slices.Contains(conn.Names(), name) {
			t.Fatalf("names after RequestName = %v", conn.Names())
		}

		_, err = conn.ReleaseName(name)
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A connection the bus takes just as it stops must not race its cleanup: go test -race
// reported the WaitGroup when the accept loop added one while the cleanup waited.
func TestStopWhileAClientDials(t *testing.T) {
	t.Parallel()

	for range 200 {
		t.Run("stop", func(t *testing.T) {
			t.Parallel()

			bus := dbustest.New(t)
			sock := strings.TrimPrefix(bus.Addr, "unix:path=")

			go func() {
				// Not the test's context: that ends before the cleanup, and so would the dialing.
				for {
					conn, err := new(net.Dialer).DialContext(context.Background(), "unix", sock)
					if err != nil {
						return // the bus has stopped
					}

					_ = conn.Close()
				}
			}()
		})
	}
}
