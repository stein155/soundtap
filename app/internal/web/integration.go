// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build integration

package web

import "github.com/stein155/soundtap/app/internal/web/firmware"

// SetTestFirmware connects the update route to the simulated flash and running image.
func (s *Server) SetTestFirmware(handler *firmware.Handler, versionFile string) func() {
	saved := osVersionFile
	osVersionFile = versionFile
	s.fw = handler

	return func() { osVersionFile = saved }
}
