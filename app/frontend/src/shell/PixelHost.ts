// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The web reads a picture's pixels from a canvas (lib/artColor.ts): no host to draw them in,
// as the app's (PixelHost.native.ts).
export function PixelHost(): null {
  return null;
}
