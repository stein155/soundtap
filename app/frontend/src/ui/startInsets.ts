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
