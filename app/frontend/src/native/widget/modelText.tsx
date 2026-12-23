// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Defs, St10, St20, St300, Wla } from '../../components/molecules/ModelArt/drawings';
import { modelKey } from '../../components/molecules/ModelArt/model';
import { svgText } from './svgText';

const DRAWING = { st10: St10, st20: St20, st300: St300, wla: Wla };
const fill = (name: string) => `url(#${name})`;

// The speaker's drawing (molecules/ModelArt) as the text a widget takes.
export function modelText(model: string, lifted: boolean): string {
  const Drawing = DRAWING[modelKey(model)];
  return svgText(
    <svg viewBox="0 0 100 100">
      <Defs id="" lifted={lifted} />
      <Drawing fill={fill} lifted={lifted} />
    </svg>
  );
}
