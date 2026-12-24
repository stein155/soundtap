// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import (
	"errors"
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

// Going back counts the trial out in one write: the count at the limit, which U-Boot raises
// past it on the next start, with upgrade_available still 1 and both slot commands as they
// were. A second call writes nothing.
func TestCountOutTrial(t *testing.T) {
	t.Parallel()

	fake := newEnvNAND(t, func(env *ubootenv.Env) {
		env.Set(bootcmdKey, bootcmdPong)
		env.Set(altKey, bootcmdPing)
		env.Set(limitKey, "3") // an older installer's
		env.Set(countKey, "1")
		env.Set(pendingKey, "1")
	})
	installer := fake.installer(pong, ping)

	for range 2 {
		err := installer.CountOutTrial(fake.read)
		if err != nil {
			t.Fatal(err)
		}
	}

	if fake.writes != 1 {
		t.Errorf("%d environment writes, want 1", fake.writes)
	}

	env := fake.env(t)

	for key, want := range map[string]string{
		countKey: "4", limitKey: "4", pendingKey: "1", bootcmdKey: bootcmdPong, altKey: bootcmdPing,
	} {
		if got, _ := env.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

// Off trial there is no other slot to go back to, so nothing is written.
func TestCountOutTrialOnlyOnTrial(t *testing.T) {
	t.Parallel()

	for name, edit := range map[string]func(*ubootenv.Env){
		"confirmed": func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPong)
			env.Set(altKey, bootcmdPing)
		},
		"an install selected the other slot": func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPing)
			env.Set(altKey, bootcmdPong)
			env.Set(pendingKey, "1")
		},
		"the fallback names the running slot": func(env *ubootenv.Env) {
			env.Set(bootcmdKey, bootcmdPong)
			env.Set(altKey, bootcmdPong)
			env.Set(pendingKey, "1")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := newEnvNAND(t, edit)

			err := fake.installer(pong, ping).CountOutTrial(fake.read)
			if !errors.Is(err, ErrNotOnTrial) || fake.writes != 0 {
				t.Errorf("CountOutTrial = %v with %d writes, want ErrNotOnTrial and none", err, fake.writes)
			}
		})
	}
}
