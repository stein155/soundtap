// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/stu"
)

func wlaNativePackage(t *testing.T) []byte {
	t.Helper()

	return universalPackage(t, stu.ExpectedSoundTapTri)
}

// The WLA NAND image was built without the mtd package, so it had none of the
// commands internal/flash shells out to. /api/firmware still answered
// "installable": true, and an install would have streamed 96 MB before dying on
// "flash_erase: not found". Refuse up front and say which tools are missing.
func TestFirmwareReportRefusesWhenTheImageHasNoMTDTools(t *testing.T) {
	t.Parallel()

	handler := installServer(t, newFakeFlash())
	handler.firmwareModel = func() (string, error) { return "wla", nil }
	handler.flashTools = func() []string { return []string{"flash_erase", "ubiformat"} }

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, checkPath,
		strings.NewReader(string(wlaNativePackage(t))))
	rec := httptest.NewRecorder()
	handler.postFirmware(rec, req)

	var rep Report

	err := json.Unmarshal(rec.Body.Bytes(), &rep)
	if err != nil {
		t.Fatalf("report is not JSON: %v (%s)", err, rec.Body)
	}

	if rep.Installable {
		t.Fatal("report says installable on an image with no flash tools")
	}

	if !strings.Contains(rep.Reason, "flash_erase") || !strings.Contains(rep.Reason, "ubiformat") {
		t.Errorf("reason = %q, want it to name the missing tools", rep.Reason)
	}
}

func TestFirmwareInstallRefusedBeforeUploadWhenToolsAreMissing(t *testing.T) {
	t.Parallel()

	handler := installServer(t, newFakeFlash())
	handler.firmwareModel = func() (string, error) { return "wla", nil }
	handler.flashTools = func() []string { return []string{"nandwrite"} }

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, installPath, strings.NewReader("not read"))
	req.Header.Set("X-SoundTap-Confirm", "install")

	rec := httptest.NewRecorder()
	handler.postFirmware(rec, req)

	if rec.Code != 501 {
		t.Fatalf("install status = %d, want 501", rec.Code)
	}

	if !strings.Contains(rec.Body.String(), "nandwrite") {
		t.Errorf("body = %q, want it to name nandwrite", rec.Body)
	}
}

// A speaker that cannot tell which slot it is running must say so in the report,
// not after a 99 MB upload. On this board two ubi.mtd= parameters on the kernel
// command line made exactly that happen.
func TestFirmwareReportSaysWhenTheSlotIsUnknown(t *testing.T) {
	t.Parallel()

	handler := installServer(t, newFakeFlash())
	handler.firmwareModel = func() (string, error) { return "wla", nil }
	handler.flashPlan = func() (flash.Target, error) { return flash.Target{}, flash.ErrUnknownSlot }

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, checkPath,
		strings.NewReader(string(wlaNativePackage(t))))
	rec := httptest.NewRecorder()
	handler.postFirmware(rec, req)

	var rep Report

	err := json.Unmarshal(rec.Body.Bytes(), &rep)
	if err != nil {
		t.Fatalf("report is not JSON: %v (%s)", err, rec.Body)
	}

	if rep.Installable {
		t.Fatal("a speaker that cannot name its running slot reported the package as installable")
	}

	if !strings.Contains(rep.Reason, "slot") {
		t.Errorf("reason = %q, want it to say the slot is the problem", rep.Reason)
	}
}

func TestMissingFlashToolsOnEmptyPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	want := []string{"flash_erase", "nandwrite", "ubiformat"}
	if got := New(nil, "").missingFlashTools(); !slices.Equal(got, want) {
		t.Errorf("missing tools = %v, want %v", got, want)
	}
}

func TestEnableInstall(t *testing.T) {
	t.Parallel()

	handler := New(nil, "")
	plan := func() (flash.Target, error) { return flash.Target{}, flash.ErrUnknownSlot }
	handler.EnableInstall(plan)

	if handler.wayBackPath != defaultWayBackMarker {
		t.Errorf("default marker = %q, want %q", handler.wayBackPath, defaultWayBackMarker)
	}

	_, err := handler.flashPlan()
	if !errors.Is(err, flash.ErrUnknownSlot) {
		t.Fatalf("plan error = %v, want unknown slot", err)
	}

	const custom = "test-marker"

	handler.wayBackPath = custom
	handler.EnableInstall(plan)

	if handler.wayBackPath != custom {
		t.Errorf("overwrote custom marker with %q", handler.wayBackPath)
	}
}
