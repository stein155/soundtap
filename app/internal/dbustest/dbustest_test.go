// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package dbustest_test

import (
	"slices"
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
