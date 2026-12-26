// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Whether something inside a control is outlined: the one mark high contrast (forced colours)
// keeps of a choice shown by a fill or a bar (ui/ChosenEdge). Inside, not on the control,
// whose own outline is its focus ring and goes after a click.
export const marks = (el: Element): boolean =>
  [...el.querySelectorAll('*')].some((c) => getComputedStyle(c).outlineStyle === 'solid');
