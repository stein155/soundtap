// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stein155/soundtap/app/internal/release"
)

func TestVersionConfirm(t *testing.T) {
	t.Parallel()

	for _, tcase := range []struct{ version, running, want string }{
		{"0.2.0", "0.2.0", confirmInstall},
		{"0.3.0", "0.2.0", confirmInstall},
		{"0.10.0", "0.9.1", confirmInstall},
		{"0.1.9", "0.2.0", confirmDowngrade},
		{"1.0.0", "1.0.1", confirmDowngrade},
		{"", "0.2.0", confirmDowngrade},
		{"0.2", "0.2.0", confirmDowngrade},
		{"stock", "0.2.0", confirmStock},
		{"stock", "", confirmStock},
		{"0.1.0", "", confirmInstall},
		// An alpha comes before the release of its number (ADR 0035).
		{"0.1.0-alpha.2", "0.1.0-alpha.1", confirmInstall},
		{"0.1.0-alpha.1", "0.1.0-alpha.1", confirmInstall},
		{"0.1.0", "0.1.0-alpha.2", confirmInstall},
		{"0.1.0-alpha.1", "0.1.0-alpha.2", confirmDowngrade},
		{"0.1.0-alpha.9", "0.1.0", confirmDowngrade},
		{"0.2.0-alpha.1", "0.1.0", confirmInstall},
		{"0.1.0-beta.1", "0.1.0", confirmDowngrade},
	} {
		if got := versionConfirm(tcase.version, tcase.running); got != tcase.want {
			t.Errorf("versionConfirm(%q, %q) = %q, want %q", tcase.version, tcase.running, got, tcase.want)
		}
	}
}

// An older release or Bose's firmware installs only with the confirmation that
// names it, and the refusal comes before the first byte is read.
func TestDowngradeAndStockNeedTheirOwnConfirmation(t *testing.T) {
	t.Parallel()

	keys, priv := testKeys(t)
	versionFile := runningVersionFile(t, "0.2.0")
	sum := sha256.Sum256([]byte("package"))

	sig := func(version string) string {
		return signed(t, priv, release.KindCore, release.ProfileProduction, version, sum[:])
	}
	for _, tcase := range []struct {
		name, sig, confirm string
		admitted           bool
	}{
		{"newer", sig("0.3.0"), confirmInstall, true},
		{"same", sig("0.2.0"), confirmInstall, true},
		{"older as install", sig("0.1.0"), confirmInstall, false},
		{"older confirmed", sig("0.1.0"), confirmDowngrade, true},
		{"stock as install", sig("stock"), confirmInstall, false},
		{"stock as downgrade", sig("stock"), confirmDowngrade, false},
		{"stock confirmed", sig("stock"), confirmStock, true},
		{"newer as downgrade", sig("0.3.0"), confirmDowngrade, false},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, installPath, untouchedBody{t})
		req.Header.Set("X-SoundTap-Confirm", tcase.confirm)
		req.Header.Set(signatureHeader, tcase.sig)

		rec := httptest.NewRecorder()
		handler := installServer(t, newFakeFlash())
		handler.releaseKeys, handler.osVersionFile = keys, versionFile

		_, admitted := handler.admitInstall(rec, req)
		if admitted != tcase.admitted {
			t.Errorf("%s: admitted = %v (status %d, %s), want %v",
				tcase.name, admitted, rec.Code, rec.Body, tcase.admitted)
		}

		if !admitted && !tcase.admitted && rec.Code != http.StatusPreconditionRequired {
			t.Errorf("%s: status %d, want 428", tcase.name, rec.Code)
		}
	}
}

// ADR 0048: a statement that verifies is a signature, whatever its profile or version and
// whatever the image's profile: an alpha signed by a release key is admitted as signed.
func TestAlphaStatementIsASignatureOnEveryImage(t *testing.T) {
	t.Parallel()

	keys, priv := testKeys(t)
	versionFile := runningVersionFile(t, "0.1.0")
	sum := sha256.Sum256([]byte("package"))

	for _, tcase := range []struct{ profile, version string }{
		{release.ProfileAlpha, "0.2.0"},
		{release.ProfileProduction, "0.2.0-alpha.1"},
		{release.ProfileProduction, "0.2.0"},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, installPath, untouchedBody{t})
		req.Header.Set("X-SoundTap-Confirm", confirmInstall)
		req.Header.Set(signatureHeader, signed(t, priv, release.KindCore, tcase.profile, tcase.version, sum[:]))

		rec := httptest.NewRecorder()
		handler := installServer(t, newFakeFlash())
		handler.releaseKeys, handler.osVersionFile = keys, versionFile

		got, admitted := handler.admitInstall(rec, req)
		if !admitted || got.unsigned {
			t.Errorf("%s %s: admitted %v (status %d, %s), unsigned %v; want admitted as signed",
				tcase.profile, tcase.version, admitted, rec.Code, rec.Body, got.unsigned)
		}
	}
}
