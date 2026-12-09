// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/release"
	"github.com/stein155/soundtap/app/internal/stu"
	"github.com/stein155/soundtap/app/internal/ubootenv/ubootenvtest"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

// trialServer is a Wireless Link running PONG on trial: an install selected it, it has not
// confirmed yet, and PING, the slot an install would write, is the one that booted before.
func trialServer(t *testing.T, nand *fakeFlash) *Handler {
	t.Helper()

	handler := wlaInstallServer(t, nand, "root=ubi0:rootfs ubi.mtd=9,2048") // running PONG
	env := soundtapEnv(t)
	env.Set("altbootcmd", "run nand_boot;")
	env.Set("bootlimit", "4")
	env.Set("upgrade_available", "1")
	env.Set("bootcount", "1")

	err := ubootenvtest.Image(nand.writes, "/dev/mtd5", "/dev/mtd4", env)
	if err != nil {
		t.Fatal(err)
	}

	return handler
}

// refusedOnTrial fails the test unless rec is the trial refusal and NAND was left alone.
func refusedOnTrial(t *testing.T, what string, rec *httptest.ResponseRecorder, nand *fakeFlash) {
	t.Helper()

	var body apierror.Body

	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusConflict || body.Code != apierror.BootUnconfirmed {
		t.Errorf("%s on a trial boot = %d %s, want 409 %s", what, rec.Code, rec.Body, apierror.BootUnconfirmed)
	}

	if writes := nandWrites(nand); len(writes) != 0 {
		t.Errorf("%s on a trial boot wrote %v", what, writes)
	}
}

// Every install route waits for the running slot's confirmation while it is on trial: an
// upload of an own build, the way back to Bose and a Core release the speaker fetched
// itself would each erase PING, the only slot that has proven it boots (ADR 0010).
func TestInstallRefusedWhileTheRunningSlotIsOnTrial(t *testing.T) {
	t.Parallel()

	nand := newFakeFlash()
	handler := trialServer(t, nand)
	strictSigning(t, handler)
	refusedOnTrial(t, "an upload", postUnsigned(t, handler, universalPackage(t, stu.ExpectedSoundTapTri), installPath,
		confirmInstall), nand)

	nand = newFakeFlash()
	handler = trialServer(t, nand)
	strictSigning(t, handler)
	refusedOnTrial(t, "the way back to Bose", postUnsigned(t, handler, stockWLAPackage(t), installPath, confirmStock),
		nand)

	keys, priv := testKeys(t)
	pkg := universalST10Package(t)
	sum := sha256.Sum256(pkg)
	nand = newFakeFlash()
	handler = trialServer(t, nand)
	handler.firmwareModel = func() (string, error) { return "st10", nil }
	handler.releaseKeys, handler.osVersionFile = keys, runningVersionFile(t, "0.1.0")
	handler.rebootFn = func() error {
		t.Error("restarted after a refused Core update")

		return nil
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/core-update", nil)

	err := handler.InstallStream(req.Context(), rec,
		func() (io.ReadCloser, int64, string, error) {
			return io.NopCloser(bytes.NewReader(pkg)), int64(len(pkg)),
				signed(t, priv, release.KindCore, release.ProfileProduction, "0.2.0", sum[:]), nil
		})
	if err != nil {
		t.Fatal(err)
	}

	refusedOnTrial(t, "a Core update", rec, nand)
}

// Once this boot is confirmed the same speaker installs, and so does one whose selection
// is confirmed or names the other slot, an install that has not booted yet.
func TestInstallGoesAheadOnceTheBootIsConfirmed(t *testing.T) {
	t.Parallel()

	installs := func(t *testing.T, s *Handler, nand *fakeFlash) {
		t.Helper()
		strictSigning(t, s)

		rec := postUnsigned(t, s, universalPackage(t, stu.ExpectedSoundTapTri), installPath, confirmInstall)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"installed":true`) {
			t.Fatalf("install = %d %s", rec.Code, rec.Body)
		}

		if got := flash.SelectedSlot(envOf(t, nand)); got != "PING" {
			t.Errorf("selected %q, want the written PING", got)
		}
	}

	t.Run("confirmed by this process", func(t *testing.T) {
		t.Parallel()

		nand := newFakeFlash()
		s := trialServer(t, nand)
		s.bootConfirmed.Store(true)
		installs(t, s, nand)
	})

	t.Run("a selection of the other slot", func(t *testing.T) {
		t.Parallel()

		nand := newFakeFlash()
		handler := wlaInstallServer(t, nand, "root=ubi0:rootfs ubi.mtd=9,2048") // running PONG, proven
		env := soundtapEnv(t)
		env.Set("bootcmd", "run nand_boot;")
		env.Set("altbootcmd", "run nand_boot2;")
		env.Set("upgrade_available", "1")

		err := ubootenvtest.Image(nand.writes, "/dev/mtd5", "/dev/mtd4", env)
		if err != nil {
			t.Fatal(err)
		}

		installs(t, handler, nand)
	})
}
