// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The same icons as index.tsx, drawn with react-native-svg in the app.
import type { ReactNode } from 'react';
import { nativeSvg } from '../../../ui/svg.native';
import { devicesIcons } from './devices';
import { navigationIcons } from './navigation';
import { playbackIcons } from './playback';
import { settingsIcons } from './settings';
import { sourcesIcons } from './sources';
import type { IconSpec, SvgAttrs } from './svg';

const specs = {
  ...playbackIcons,
  ...navigationIcons,
  ...devicesIcons,
  ...sourcesIcons,
  ...settingsIcons,
};

export type IconName = keyof typeof specs;

type IconComponent = (p: SvgAttrs) => ReactNode;

const draw =
  ({ svg, body }: IconSpec): IconComponent =>
  (p) =>
    nativeSvg(
      <svg {...svg} {...p}>
        {body}
      </svg>
    );

export const Icon = Object.fromEntries(
  Object.entries(specs).map(([name, spec]) => [name, draw(spec)])
) as Record<IconName, IconComponent>;
