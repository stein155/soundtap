// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package readahead

// ByteRate exposes byteRate to the tests.
var ByteRate = byteRate //nolint:gochecknoglobals // test-only export

// Buffered reports the queued bytes.
func (s *Stream) Buffered() int { return s.q.len() }
