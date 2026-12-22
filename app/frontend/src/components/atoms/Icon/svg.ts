// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, SVGProps } from 'react';

export type SvgAttrs = SVGProps<SVGSVGElement>;

// One icon as data: the <svg> attributes and what it draws. index.tsx turns each
// into a component.
export interface IconSpec {
  svg: SvgAttrs;
  body: ReactNode;
}

// A line icon on the 24px grid with round caps and joins (the Radio v3 default).
export const line = (strokeWidth = '1.6'): SvgAttrs => ({
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth,
  strokeLinecap: 'round',
  strokeLinejoin: 'round',
});

// A line icon with round caps and the default (mitre) joins.
export const capped = (strokeWidth = '1.6'): SvgAttrs => ({
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth,
  strokeLinecap: 'round',
});

// A filled glyph on the 24px grid.
export const solid: SvgAttrs = { viewBox: '0 0 24 24', fill: 'currentColor' };

// Whether every icon of the set was drawn.
function drewAll<K extends string, C>(
  all: Record<K, IconSpec>,
  drawn: Partial<Record<K, C>>
): drawn is Record<K, C> {
  return Object.keys(all).every((name) => name in drawn);
}

// Every spec of a set as a component, under the same names: the web's and the app's.
export function drawAll<K extends string, C>(
  all: Record<K, IconSpec>,
  draw: (spec: IconSpec) => C
): Record<K, C> {
  const drawn: Partial<Record<K, C>> = {};
  for (const name in all) if (Object.hasOwn(all, name)) drawn[name] = draw(all[name]);
  if (!drewAll(all, drawn)) throw new Error('an icon was not drawn');
  return drawn;
}
