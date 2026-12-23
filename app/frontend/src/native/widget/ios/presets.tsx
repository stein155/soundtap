// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Voltra } from '@use-voltra/ios';
import type { ReactElement } from 'react';
import {
  Act,
  Art,
  Cover,
  EDGE,
  FONT,
  Words,
  Press,
  drawnFor,
  lineOf,
  wash,
  type Env,
  type Look,
} from './parts';
import { changes, type Shown } from './shown';

// The large widget: the six presets as the app lists them, over the bar of what plays. In two
// columns, or in one where iOS gives it the height.

const BAR = 52;

// The app's equalizer, standing still, beside the preset that plays.
function Bars({ colour }: { readonly colour: string }): ReactElement {
  return (
    <Voltra.HStack spacing={2} alignment="bottom">
      {[6, 10, 4, 8].map((height, i) => (
        <Voltra.View
          key={`${i + 1}`}
          style={{ width: 2.5, height, borderRadius: 1.25, backgroundColor: colour }}
        />
      ))}
    </Voltra.HStack>
  );
}

type Slot = Look & { readonly index: number; readonly cover: number };

function Row({ index, cover, ...look }: Slot): ReactElement {
  const { drawn, shown, c, tinted } = look;
  const preset = drawn.presets[index] ?? null;
  const on = drawn.active === index;
  return (
    <Voltra.HStack spacing={0} style={{ flex: 1, paddingRight: 8 }}>
      <Voltra.View
        style={{
          width: 3,
          height: cover - 8,
          marginLeft: 6,
          borderRadius: 1.5,
          backgroundColor: on ? c.ink : 'transparent',
        }}
      />
      <Voltra.ZStack style={{ width: 12, marginLeft: EDGE - 10, marginRight: 8 }}>
        <Words text={String(index + 1)} size={14} font={FONT.regular} colour={c.ink} />
      </Voltra.ZStack>
      {preset === null ? (
        <Voltra.View
          style={{
            width: cover,
            height: cover,
            borderRadius: 6,
            borderWidth: 1.5,
            borderColor: c.borderStrong,
          }}
        />
      ) : (
        <Cover station={preset} size={cover} radius={6} c={c} tinted={tinted} />
      )}
      <Voltra.HStack style={{ marginLeft: 9 }}>
        <Words
          text={preset?.name ?? shown.empty ?? ''}
          size={cover > 30 ? 14 : 12}
          font={on ? FONT.bold : FONT.medium}
          colour={preset === null ? c.ink3 : c.ink}
          lines={2}
        />
      </Voltra.HStack>
      <Voltra.Spacer minLength={4} />
      {on &&
        (drawn.starting ? (
          <Voltra.Symbol name="ellipsis" size={13} tintColor={c.ink} />
        ) : (
          <Bars colour={c.ink} />
        ))}
    </Voltra.HStack>
  );
}

function Preset(slot: Slot): ReactElement {
  const { index, speaker, drawn } = slot;
  if ((drawn.presets[index] ?? null) === null) return <Row {...slot} />;
  return (
    <Press tap={{ on: 'preset', index, speaker }} grow>
      <Row {...slot} />
    </Press>
  );
}

function Column({
  from,
  count,
  ...look
}: Look & { readonly from: number; readonly count: number }): ReactElement {
  return (
    <Voltra.VStack spacing={0} style={{ flex: 1 }}>
      {Array.from({ length: count }, (_, i) => (
        <Preset {...look} key={i} index={from + i} cover={count > 3 ? 36 : 27} />
      ))}
    </Voltra.VStack>
  );
}

function Bar(look: Look): ReactElement {
  const { drawn, c } = look;
  const { playing } = drawn;
  return (
    <Voltra.HStack
      spacing={0}
      style={{
        height: BAR,
        paddingLeft: EDGE,
        paddingRight: 6,
        ...wash(look),
      }}
    >
      <Art {...look} size={34} />
      <Voltra.VStack spacing={1} alignment="leading" style={{ marginLeft: 12 }}>
        <Words
          text={playing?.name ?? drawn.name}
          size={14}
          font={FONT.bold}
          colour={playing === null ? c.ink : '#ffffff'}
        />
        <Words
          text={lineOf(look)}
          size={12}
          font={FONT.regular}
          colour={playing === null ? c.ink3 : '#ececec'}
        />
      </Voltra.VStack>
      <Voltra.Spacer minLength={4} />
      <Act {...look} size={playing === null ? 16 : 20} />
    </Voltra.HStack>
  );
}

export const timeline = changes;

export default function Presets(shown: Shown, env: Env): ReactElement {
  return drawnFor(shown, env, (look) => (
    <Voltra.VStack
      spacing={0}
      style={{ flex: 1 }}
      modifiers={[Voltra.modifiers.containerBackground(look.c.surface)]}
    >
      <Voltra.HStack spacing={0} style={{ flex: 1, paddingTop: 7, paddingBottom: 4 }}>
        {env.widgetFamily === 'systemLarge' ? (
          <Column {...look} from={0} count={6} />
        ) : (
          <>
            <Column {...look} from={0} count={3} />
            <Column {...look} from={3} count={3} />
          </>
        )}
      </Voltra.HStack>
      {look.drawn.playing === null && (
        <Voltra.View style={{ height: 1, backgroundColor: look.c.borderStrong }} />
      )}
      <Bar {...look} />
    </Voltra.VStack>
  ));
}
