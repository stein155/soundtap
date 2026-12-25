// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The insets of the screen the app opened on (native/whenMeasured.tsx), for the tokens
// (tokens.native.ts), which take them once.
interface Insets {
  readonly top: number;
  readonly bottom: number;
}

let measured: Insets | null = null;

export function setStartInsets(insets: Insets): void {
  measured = insets;
}

export const startInsets = (): Insets | null => measured;

// How much of the safe area under the screen a bar at its foot may use (tokens' safeBottomPad).
// An iPhone's home indicator and Android's gesture handle are a line in the lowest part of it,
// and the bar takes `clear` points of the rest. Android's three buttons fill theirs, 48 points
// of it: a bar that ran on under them lost its lowest points, picture, text and touches, behind
// them. Android does not say which of the two it shows: 40 points is a height between a handle's
// (16 to 24) and the buttons' (48 and more).
export const barClear = (os: string, bottom: number, clear: number): number =>
  os === 'android' && bottom >= 40 ? 0 : clear;
