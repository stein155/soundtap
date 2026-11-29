// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import (
	"testing"

	"github.com/stein155/soundtap/app/internal/ubootenv"
)

// The running slot is on trial only while an install's selection of it waits for its
// confirm and the fallback leads to the other slot; read through fw_printenv, as on the
// speaker.
func TestRunningOnTrial(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		edit  func(*ubootenv.Env)
		trial bool
	}{
		{"new slot before its confirm", func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPong)
			env.Set(altKey, bootcmdPing)
			env.Set(pendingKey, "1")
		}, true},
		{"confirmed", func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPong)
			env.Set(altKey, bootcmdPing)
		}, false},
		{"an install selected the other slot", func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPing)
			env.Set(altKey, bootcmdPong)
			env.Set(pendingKey, "1")
		}, false},
		{"the fallback names the running slot too", func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPong)
			env.Set(altKey, bootcmdPong)
			env.Set(pendingKey, "1")
		}, false},
		{"no fallback", func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPong)
			env.Delete(altKey)
			env.Set(pendingKey, "1")
		}, false},
		{"stock", func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPong)
			env.Delete(altKey)
			env.Delete(pendingKey)
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := newEnvNAND(t, test.edit)

			trial, err := fake.installer(pong, ping).RunningOnTrial(fake.read)
			if err != nil {
				t.Fatal(err)
			}

			if trial != test.trial {
				t.Errorf("RunningOnTrial = %v, want %v", trial, test.trial)
			}
		})
	}
}
