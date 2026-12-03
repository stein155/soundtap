// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/install"
	"github.com/stein155/soundtap/app/internal/stu"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

// defaultWayBackMarker records how far the way back to Bose got in this boot. It is on
// /run, so a restart forgets it, together with the kernel command line it corrects: from
// then on the U-Boot that booted is the one on NAND again, and it says what it reads.
const defaultWayBackMarker = "/run/soundtap/way-back"

// wayBackMarkerMode is the marker's mode: soundtapd reads it back, nothing else does.
const wayBackMarkerMode = 0o600

// wayBack is how far the way back to Bose got in this boot; zero is no way back.
type wayBack int32

const (
	// wayBackLegacyEnv: the environment is the single 8 KiB copy Bose's U-Boot reads
	// (UseLegacyEnv), and Bose's boot chain may be on NAND. Every later environment write in
	// this boot keeps that format, whatever the command line of the U-Boot that booted says
	// (ADR 0010): our U-Boot reads that copy too, and Bose's reads no other.
	wayBackLegacyEnv wayBack = iota + 1
	// wayBackBose: Bose's boot chain and Bose's slot recipes are on NAND, and the environment
	// selects Bose's slot. No install runs again before a restart.
	wayBackBose
)

// word is the marker's contents for state.
func (state wayBack) word() string {
	switch state {
	case wayBackLegacyEnv:
		return "legacy-env"
	case wayBackBose:
		return "bose"
	default:
		return ""
	}
}

// errBoseInstalled refuses an install after the way back to Bose finished in this boot: the
// environment then holds Bose's slot recipes, which boot the SoundTap slot no install could
// hold on to while it rewrote the other one.
var errBoseInstalled = errors.New("the speaker starts Bose's software, installed and selected, at its next " +
	"restart: restart it now, and to stay on SoundTap install SoundTap again from there")

// wayBack is how far the way back got in this boot: what this soundtapd recorded, or what
// one before it in the same boot did.
func (s *Handler) wayBack() wayBack {
	state := wayBack(s.wayBackState.Load())
	if s.wayBackPath == "" {
		return state
	}

	raw, err := os.ReadFile(s.wayBackPath)
	if err != nil {
		return state
	}

	for word := range bytes.FieldsSeq(raw) {
		for _, recorded := range []wayBack{wayBackLegacyEnv, wayBackBose} {
			if string(word) == recorded.word() && recorded > state {
				state = recorded
			}
		}
	}

	return state
}

// noteWayBack records state for the rest of this boot, in this process and in the marker
// on /run that a restarted soundtapd reads. It never moves back.
func (s *Handler) noteWayBack(state wayBack) error {
	if state <= s.wayBack() {
		return nil
	}

	s.wayBackState.Store(int32(state))

	path := s.wayBackPath
	if path == "" {
		return nil
	}

	err := os.MkdirAll(filepath.Dir(path), stagingDirMode)
	if err == nil {
		err = os.WriteFile(path, []byte(state.word()+"\n"), wayBackMarkerMode)
	}

	if err != nil {
		return fmt.Errorf("recording the environment format for this boot: %w", err)
	}

	return nil
}

// plan is this speaker's NAND layout for an environment write: the install's plan where one
// is wired (tests wire a fake), the live one otherwise. After the way back converted the
// environment in this boot, it is the single 8 KiB copy until the restart, though the
// command line of our U-Boot still says redundant: a write in that format would leave Bose's
// U-Boot on its built-in default.
func (s *Handler) plan() (flash.Target, error) {
	plan := s.flashPlan
	if plan == nil {
		plan = install.LivePlan
	}

	target, err := plan()
	if err != nil {
		return target, err
	}

	if s.wayBack() >= wayBackLegacyEnv {
		target.EnvRedundant = false
	}

	return target, nil
}

// refuseAfterBose answers w and returns true once the way back to Bose finished in this boot.
func (s *Handler) refuseAfterBose(w http.ResponseWriter) bool {
	if s.wayBack() < wayBackBose {
		return false
	}

	apiError(w, http.StatusConflict, errBoseInstalled.Error())

	return true
}

// installStock is the way back to Bose once the package checked out: its rootfs is in the
// slot the speaker is not running, nothing selects that slot, and the kernel is staged. The
// order is the USB stick's (rt_bose_finish, ADR 0130), and ADR 0009 lists what a power cut
// leaves at each step:
//
//  1. Bose's SPL and U-Boot checked, and which copies differ.
//  2. Bose's kernel into the slot, read back.
//  3. Our slot recipes, which our U-Boot boots Bose's slot with (slot_boot's stock_args arm)
//     and Bose's U-Boot runs as well.
//  4. The slot selected, without SoundTap's markers.
//  5. The environment into the single 8 KiB copy (UseLegacyEnv), with Bose's own entries
//     when it lacks them, recorded for this boot.
//  6. Bose's SPL and U-Boot where they differ, in the way-back order of ADR 0009.
//  7. Bose's slot recipes (InstallStockRecipes), now that Bose's U-Boot is on NAND.
//
// No step runs our SPL with Bose's U-Boot or Bose's SPL with ours on a slot that is not
// selected yet. It answers w and returns false when a step fails.
func (s *Handler) installStock(w http.ResponseWriter, job *installJob, pkg *stu.Package) bool {
	changing, ok := s.checkBootloaders(w, job, pkg)
	if !ok {
		return false
	}
	// Step 5 needs the environment to fit Bose's 8 KiB. Checked before step 2, so a speaker
	// whose environment does not is refused with nothing selected, as the USB stick refuses
	// it (soundtap.recovery=-27), instead of stopping halfway.
	err := job.inst.CheckLegacyEnvFits(job.read)
	if err != nil {
		s.logger().Warn("way back to Bose refused", "err", err.Error())
		apiErrorCode(w, http.StatusPreconditionFailed, apierror.PreconditionFailed,
			"Bose's software was not installed, nothing selected: "+err.Error())

		return false
	}

	err = job.inst.WriteKernel(job.read, job.files.kernel.Name())
	if err != nil {
		s.fail(w, "writing the kernel failed", err)

		return false
	}

	err = job.inst.InstallMainlineRecipes(job.read, install.BootVariant(job.req.model))
	if err != nil {
		s.fail(w, "the package was not installed", err)

		return false
	}

	if !s.selectSlot(w, job, nil) {
		return false
	}

	target := job.req.target
	// From here a failure leaves Bose's slot selected, booting under the boot chain on NAND
	// with our recipes. Sent again in this boot, the package holds the running slot first.
	selected := fmt.Sprintf("Bose's software is in %s and selected, but its boot chain is not complete; "+
		"send Bose's file again before you restart (restarted, %s starts with SoundTap's boot chain)",
		target.Alternate.Name, target.Alternate.Name)

	err = job.inst.UseLegacyEnv(job.read)
	if err == nil {
		err = s.noteWayBack(wayBackLegacyEnv)
	}

	if err != nil {
		s.fail(w, selected, err)

		return false
	}

	if len(changing) > 0 {
		job.bootloaders = changing

		err = install.WriteBootloaders(job.run, job.read, job.files.mlo.Name(), job.files.uboot.Name(), false, s.log)
		if err != nil {
			s.fail(w, selected+": writing bootloaders failed", err)

			return false
		}
	}

	err = job.inst.InstallStockRecipes(job.read)
	if err != nil {
		s.fail(w, "the stock bootloaders were written but the environment still holds the SoundTap boot "+
			"recipes", err)

		return false
	}

	err = s.noteWayBack(wayBackBose)
	if err != nil && s.log != nil {
		// This process refuses further installs anyway; only a restarted one would not.
		s.log.Warn("way back to Bose", "err", err)
	}

	return s.reportInstalled(w, job, pkg)
}
