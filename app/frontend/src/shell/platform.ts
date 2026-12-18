// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What a platform puts in place before the first render. The web page needs nothing: the
// browser's fetch and EventSource reach the speaker that served it (platform.desktop.ts).
export function installPlatform(): void {
  // Nothing to install.
}
