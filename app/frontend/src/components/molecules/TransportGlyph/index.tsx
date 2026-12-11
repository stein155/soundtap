// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Icon } from '../../atoms/Icon';
import type { Transport } from '../../../lib/playback';
import type { ReactElement } from 'react';

const GLYPHS: Record<Transport, (typeof Icon)['play']> = {
  play: Icon.play,
  resume: Icon.play,
  pause: Icon.pause,
  stop: Icon.stop,
};

// The play, pause or stop glyph for what a transport button will do.
// size and colour: as its button draws it (left out, the icon's own, in the text's colour).
export function TransportGlyph({
  action,
  size,
  color,
}: {
  readonly action: Transport;
  readonly size?: number;
  readonly color?: string;
}): ReactElement {
  const Glyph = GLYPHS[action];
  const drawn = size === undefined ? {} : { width: size, height: size };
  return <Glyph {...drawn} style={color === undefined ? undefined : { display: 'block', color }} />;
}
