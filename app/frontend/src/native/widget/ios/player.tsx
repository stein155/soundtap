// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Voltra } from '@use-voltra/ios';
import type { ReactElement } from 'react';
import { Act, Art, FONT, Words, drawnFor, lineOf, wash, type Env } from './parts';
import { changes, type Shown } from './shown';

// The small widget: what plays on a speaker, or the speaker itself.

export const timeline = changes;

export default function Player(shown: Shown, env: Env): ReactElement {
  return drawnFor(shown, env, (look) => {
    const { drawn, c } = look;
    const { playing } = drawn;
    return (
      <Voltra.VStack
        spacing={0}
        alignment="leading"
        style={{
          flex: 1,
          padding: 14,
          ...wash(look),
        }}
        modifiers={[Voltra.modifiers.containerBackground(c.surface)]}
      >
        <Voltra.HStack spacing={0} alignment="top">
          <Art {...look} size={60} />
          <Voltra.Spacer />
          <Act {...look} size={playing === null ? 18 : 24} />
        </Voltra.HStack>
        <Voltra.Spacer />
        <Words
          text={playing?.name ?? drawn.name}
          size={15}
          font={FONT.bold}
          colour={playing === null ? c.ink : '#ffffff'}
          lines={2}
        />
        <Words
          text={lineOf(look)}
          size={12}
          font={FONT.regular}
          colour={playing === null ? c.ink3 : '#ececec'}
          lines={2}
        />
      </Voltra.VStack>
    );
  });
}
