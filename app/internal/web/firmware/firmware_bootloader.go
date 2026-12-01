// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"fmt"
	"net/http"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/install"
	"github.com/stein155/soundtap/app/internal/stu"
)

// checkBootloaders holds the package's staged MLO and U-Boot to this board and reports
// which boot chain copies differ from them, or read back right only after many ECC
// corrections. Nothing is written. It answers w and returns false when that fails.
func (s *Handler) checkBootloaders(w http.ResponseWriter, job *installJob, pkg *stu.Package) ([]string, bool) {
	mlo, uboot := job.files.mlo, job.files.uboot
	// Both staged bootloaders must be on disk before anything is written from them;
	// the error used to be scoped to the if and lost.
	err := mlo.Sync()
	if err == nil {
		err = uboot.Sync()
	}

	if err == nil {
		err = install.VerifyBootloaders(pkg, job.req.model, mlo.Name(), uboot.Name())
	}

	var changing []string
	if err == nil {
		changing, err = install.BootloadersChanging(job.read, mlo.Name(), uboot.Name())
	}

	if err != nil {
		s.fail(w, "the package was not installed", err)

		return nil, false
	}

	return changing, true
}

// installBootloaders writes a SoundTap package's MLO and U-Boot to mtd0-mtd4 when they
// differ from what the board runs, with the recipes the chain runs. Bose's package goes
// through installStock instead. It answers w and returns false when that fails.
func (s *Handler) installBootloaders(w http.ResponseWriter, job *installJob, pkg *stu.Package) bool {
	// An ordinary update carries the chain the board already runs, and then nothing
	// at mtd0-mtd4 is touched.
	changing, ok := s.checkBootloaders(w, job, pkg)
	if !ok {
		return false
	}

	if len(changing) > 0 {
		job.bootloaders = changing

		return s.replaceBootloaders(w, job)
	}
	// The board already runs this chain; bring its recipes in line with it too. The
	// install is done by the build before this one, so a chain that changed its recipes
	// (ADR 0040) gets them only from the next install. Nothing is written when they match.
	err := job.inst.InstallMainlineRecipes(job.read, install.BootVariant(job.req.model))
	if err != nil {
		s.fail(w, "the package was not installed", err)

		return false
	}

	return true
}

// replaceBootloaders writes a SoundTap package's staged boot chain, with the environment
// recipes the new chain runs. It answers w and returns false when that fails.
func (s *Handler) replaceBootloaders(w http.ResponseWriter, job *installJob) bool {
	// Our U-Boot cannot run Bose's slot recipes (nboot.e), so ours go in first.
	// They boot under Bose's U-Boot as well, so every moment of the bootloader
	// write below still has recipes the chain on NAND can run.
	err := job.inst.InstallMainlineRecipes(job.read, install.BootVariant(job.req.model))
	if err != nil {
		s.fail(w, "the package was not installed", err)

		return false
	}

	err = install.WriteBootloaders(job.run, job.read, job.files.mlo.Name(), job.files.uboot.Name(), true, s.log)
	if err != nil {
		s.fail(w, "writing bootloaders failed", err)

		return false
	}

	return true
}

// selectInstalledSlot points the boot environment at the slot just written and
// answers w with the report.
//
// On this board the environment is the slot selector -- bootcmd runs nand_boot
// or nand_boot2 -- so an install that does not rewrite it is never booted. This
// endpoint used to warn about that instead of doing it, which is why a PONG
// install appeared to do nothing. Last, and only once the slot is bootable: if
// it fails, the speaker still boots what it boots now.
//
// Every model, not only the Wireless Link. An ST10 used to pick its slot from the
// name in the kernel header, so writing a slot was enough; that stopped being true
// the moment a SoundTap install rewrote its environment, and bootcmd has decided
// ever since. Measured on the speaker on 2026-09-20: an install reported PING
// written, the speaker rebooted, and /proc/cmdline still said ubi.mtd=9 -- PONG,
// the slot it was already running. SelectSlot refuses to point bootcmd at an entry
// the environment does not have, so a board that never saw our installer keeps
// booting what it boots now rather than dropping into a U-Boot prompt.
func (s *Handler) selectInstalledSlot(w http.ResponseWriter, job *installJob, pkg *stu.Package) bool {
	var markers []string
	if pkg.Native {
		markers = flash.SoundTapMarkers(job.req.target.PersistentName)
	}

	return s.selectSlot(w, job, markers) && s.reportInstalled(w, job, pkg)
}

// selectSlot settles a pending fallback and points the environment at the slot just
// written: with SoundTap's markers, which arm the fallback, for a SoundTap package, and none
// for Bose's. It answers w and returns false when that fails.
func (s *Handler) selectSlot(w http.ResponseWriter, job *installJob, markers []string) bool {
	target := job.req.target
	// Settle a pending fallback first, so it cannot later put back the slot this selects.
	err := s.settleBootGuard((*flash.Installer).ConfirmPendingBoot)
	if err != nil && s.log != nil {
		s.log.Warn("boot guard", "err", err)
	}

	err = job.inst.SelectBootSlot(job.read, target.Alternate, markers)
	if err != nil {
		s.fail(w, fmt.Sprintf("%s was written but could not be selected; the speaker still boots %s",
			target.Alternate.Name, target.Running.Name), err)

		return false
	}

	return true
}

// The codes of an install's result (Report.ReasonCode).
const (
	resultInstalled  = "installed"
	resultRestarting = "installed_restarting"
	resultUnsaved    = "installed_unsaved"
)

// reportInstalled saves the install's recovery state and answers w with the report, once
// the slot is written and selected. It returns true only when the speaker restarts into
// it on its own.
func (s *Handler) reportInstalled(w http.ResponseWriter, job *installJob, pkg *stu.Package) bool {
	target := job.req.target
	rep := s.describe(pkg)

	rep.ReasonCode = resultInstalled
	rep.Reason = fmt.Sprintf("Installed into %s and selected it. Reboot to run it; "+
		"%s still holds the firmware you are running now.",
		target.Alternate.Name, target.Running.Name)

	if job.req.restart {
		rep.Restarting = true
		rep.ReasonCode = resultRestarting
		rep.Reason = fmt.Sprintf("Installed into %s and selected it. The speaker restarts into it now; "+
			"%s still holds the firmware you are running now.",
			target.Alternate.Name, target.Running.Name)
	}

	err := s.persistFirmwarePending(target.Alternate.Name, &rep)
	if err != nil {
		if s.log != nil {
			s.log.Error("firmware recovery state", "err", err)
		}
		// Without the saved report the speaker does not restart on its own: the owner
		// reads why first.
		rep.Restarting = false
		rep.ReasonCode = resultUnsaved
		rep.ReasonDetail = err.Error()
		rep.Reason = fmt.Sprintf("Installed into %s and selected it. Reboot to run it; "+
			"%s still holds the firmware you are running now. Recovery status was not saved: %s",
			target.Alternate.Name, target.Running.Name, err)
	}

	rep.Installed = true
	rep.Slot, rep.RunningSlot = target.Alternate.Name, target.Running.Name
	rep.Bootloaders = job.bootloaders
	s.writeJSON(w, rep)

	return rep.Restarting
}
