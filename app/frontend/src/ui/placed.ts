// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Where a box lands on its page, for the page spacing (ui/pageSlot.ts): its top, from its
// layout.
interface Layout {
  readonly nativeEvent: { readonly layout: { readonly y: number } };
}

export function placed(onY: ((y: number) => void) | undefined): {
  onLayout?: (e: Layout) => void;
} {
  return onY ? { onLayout: (e) => onY(e.nativeEvent.layout.y) } : {};
}
