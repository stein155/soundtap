// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build !linux

package wifi

import "errors"

// Find pins nothing without pidfd_open, so stopDaemon signals nothing (a build check only:
// the speakers run Linux).
func (OS) Find(int, string, string) (Proc, error) { //nolint:ireturn // as Sys.Find
	return nil, errors.ErrUnsupported
}
