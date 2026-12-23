// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Children, createElement, isValidElement, type ReactNode } from 'react';
import type { IconSpec } from '../../components/atoms/Icon/svg';

// The app's drawings are SVG elements (atoms/Icon, molecules/ModelArt). A widget takes an SVG
// as text: this writes one out, so the drawings stay in one place.

// SVG's own names that keep their capitals; React writes every other one in camelCase.
const AS_IS = new Set(['viewBox', 'patternUnits', 'gradientUnits']);
const attribute = (name: string) =>
  AS_IS.has(name) ? name : name.replace(/[A-Z]/gu, (c) => `-${c.toLowerCase()}`);

export function svgText(nodes: ReactNode): string {
  return Children.toArray(nodes).map(written).join('');
}

function written(node: ReactNode): string {
  if (!isValidElement<Record<string, unknown>>(node)) return '';
  const { type, props } = node;
  if (typeof type === 'function') {
    // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- the drawings are plain functions without hooks
    return written((type as (p: unknown) => ReactNode)(props));
  }
  // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- children is always a ReactNode
  const inside = svgText(props['children'] as ReactNode);
  if (typeof type !== 'string') return inside;
  const attributes = Object.entries(props)
    .filter(([, v]) => typeof v === 'string' || typeof v === 'number')
    .map(([k, v]) => ` ${attribute(k)}="${String(v)}"`)
    .join('');
  return `<${type}${attributes}>${inside}</${type}>`;
}

// An icon in one colour.
export const iconText = ({ svg, body }: IconSpec, colour: string): string =>
  svgText(createElement('svg', svg, body)).replaceAll('currentColor', colour);
