// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

//go:build !linux

package soloist

// freeSpace is Linux-only; a development machine counts as having room.
func freeSpace(string) (int64, error) { return maxArchive + maxUnpacked + tmpMargin, nil }
