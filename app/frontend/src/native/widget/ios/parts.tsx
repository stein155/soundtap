// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Voltra, type WidgetEnvironment } from '@use-voltra/ios';
import type { ReactElement } from 'react';
import { dark, liftedDisc, light } from '../../../ui/palette';
import { darker } from '../darker';
import { artKey, heldAt, tapId, type Drawn, type Shown, type Station, type Tap } from './shown';

// What the two widgets share. Voltra draws them with SwiftUI from its own few elements, so the
// app's components cannot be in there (../parts.tsx has the same for Android).

export type Env = WidgetEnvironment<{ speaker?: string } | undefined>;

export interface Look {
  readonly drawn: Drawn;
  readonly speaker: string;
  readonly shown: Shown;
  readonly c: typeof light;
  // On the dark theme the speaker's drawing is lifted (molecules/ModelArt).
  readonly lifted: boolean;
  // On a tinted home screen iOS paints everything in one colour, and keeps only how see-through
  // it is: a filled plate would hide what is on it.
  readonly tinted: boolean;
}

const HAZE = 'rgba(255, 255, 255, 0.2)';

export const FONT = {
  regular: 'Montserrat-Regular',
  medium: 'Montserrat-Medium',
  bold: 'Montserrat-Bold',
};
export const EDGE = 16;

// Voltra reads its text as Markdown: a name keeps its own stars and underscores.
export const plain = (text: string): string => text.replace(/[\\`*_[\]~<]/gu, '\\$&');

// What the bar of what plays is painted with; without anything playing, or on a tinted home
// screen, it is as the rest of the widget.
export const wash = ({ drawn: { playing }, tinted }: Look): { backgroundImage?: string } =>
  playing === null || tinted
    ? {}
    : {
        backgroundImage: `linear-gradient(to right, ${darker(playing.colour, 0.4)}, ${darker(playing.colour, 0.52)})`,
      };

export function Words({
  text,
  size,
  font,
  colour,
  lines = 1,
}: {
  readonly text: string;
  readonly size: number;
  readonly font: string;
  readonly colour: string;
  readonly lines?: number;
}): ReactElement {
  return (
    <Voltra.Text
      numberOfLines={lines}
      multilineTextAlignment="left"
      style={{ fontSize: size, fontFamily: font, color: colour }}
    >
      {plain(text)}
    </Voltra.Text>
  );
}

// A button that is only what is in it: iOS would give it a shape and a tint of its own.
export function Press({
  tap,
  children,
  grow = false,
}: {
  readonly tap: Tap;
  readonly children: ReactElement;
  readonly grow?: boolean;
}): ReactElement {
  return (
    <Voltra.Button id={tapId(tap)} buttonStyle="plain" style={grow ? { flex: 1 } : {}}>
      {children}
    </Voltra.Button>
  );
}

// A picture over its letters, which show until the picture is there.
export function Cover({
  station,
  size,
  radius,
  c,
  tinted,
}: Pick<Look, 'c' | 'tinted'> & {
  readonly station: Station;
  readonly size: number;
  readonly radius: number;
}): ReactElement {
  const box = { width: size, height: size, borderRadius: radius };
  if (station.cover !== null) {
    const base64 = station.cover.slice(station.cover.indexOf(',') + 1);
    return (
      <Voltra.Image
        source={{ base64 }}
        resizeMode="cover"
        accentedRenderingMode="fullColor"
        style={{ ...box, backgroundColor: tinted ? HAZE : c.logoPlate }}
      />
    );
  }
  return (
    <Voltra.ZStack style={{ ...box, backgroundColor: tinted ? HAZE : station.colour }}>
      <Words text={station.mark} size={Math.round(size * 0.4)} font={FONT.bold} colour="#ffffff" />
    </Voltra.ZStack>
  );
}

function Glyph({
  name,
  size,
  colour,
  plate,
  radius,
}: {
  readonly name: string;
  readonly size: number;
  readonly colour: string;
  readonly plate: string;
  readonly radius: number;
}): ReactElement {
  return (
    <Voltra.ZStack
      style={{ width: size, height: size, borderRadius: radius, backgroundColor: plate }}
    >
      <Voltra.Symbol name={name} size={Math.round(size * 0.5)} tintColor={colour} />
    </Voltra.ZStack>
  );
}

// The bar's picture: the artwork, an input's symbol, or the dots while a station starts. The
// speaker's own drawing where nothing plays.
export function Art({ size, ...look }: Look & { readonly size: number }): ReactElement {
  const { drawn, c, lifted, tinted } = look;
  const { playing, starting, input } = drawn;
  if (playing === null) {
    const drawing = Math.round(size * 0.74);
    const round = lifted ? liftedDisc : c.surface2;
    return (
      <Voltra.ZStack
        style={{
          width: size,
          height: size,
          borderRadius: size / 2,
          backgroundColor: tinted ? HAZE : round,
        }}
      >
        <Voltra.Image
          source={{ assetName: artKey(drawn.model, lifted) }}
          resizeMode="contain"
          accentedRenderingMode="fullColor"
          fallback={
            <Voltra.Symbol
              name="hifispeaker.fill"
              size={Math.round(size * 0.5)}
              tintColor={c.ink2}
            />
          }
          style={{ width: drawing, height: drawing }}
        />
      </Voltra.ZStack>
    );
  }
  const plate = { size, radius: 4 };
  if (starting)
    return (
      <Glyph {...plate} name="ellipsis" colour="#111111" plate={tinted ? HAZE : c.logoPlate} />
    );
  if (input !== null)
    return <Glyph {...plate} name={input} colour={c.ink2} plate={tinted ? HAZE : c.surface2} />;
  return <Cover {...plate} station={playing} c={c} tinted={tinted} />;
}

// What a widget says beside its picture.
export function lineOf({ drawn, shown }: Look): string {
  if (drawn.playing === null) return drawn.line;
  const line = drawn.starting ? (shown.connecting ?? '') : drawn.line;
  return [drawn.name, line].filter(Boolean).join(' · ');
}

// The button of what plays, or the one that asks the speaker again.
export function Act({ size, ...look }: Look & { readonly size: number }): ReactElement | null {
  const { drawn, speaker, c } = look;
  const { playing, button } = drawn;
  if (playing !== null && button === null) return null;
  const colour = playing === null ? c.ink : '#ffffff';
  return (
    <Press tap={{ on: playing === null ? 'refresh' : 'button', speaker }}>
      <Voltra.ZStack style={{ width: 44, height: 44 }}>
        <Voltra.Symbol
          name={playing === null ? 'arrow.clockwise' : (button ?? '')}
          size={size}
          tintColor={colour}
        />
      </Voltra.ZStack>
    </Press>
  );
}

// The speaker a widget is for, in the phone's theme; or the line that opens the app, which has
// not found one yet.
export function drawnFor(shown: Shown, env: Env, draw: (look: Look) => ReactElement): ReactElement {
  const lifted = env.colorScheme === 'dark';
  const c = lifted ? dark : light;
  const tinted = env.widgetRenderingMode === 'accented';
  const { speakers = {}, usual = '' } = shown;
  const chosen = env.configuration?.speaker ?? '';
  const speaker = [chosen, usual, '', ...Object.keys(speakers)].find(
    (id) => speakers[id] !== undefined
  );
  const drawn = speaker === undefined ? undefined : speakers[speaker];
  if (speaker === undefined || drawn === undefined) {
    return (
      <Voltra.ZStack
        style={{ flex: 1, padding: EDGE }}
        modifiers={[Voltra.modifiers.containerBackground(c.surface)]}
      >
        <Voltra.Text
          multilineTextAlignment="center"
          style={{ fontSize: 14, fontFamily: FONT.bold, color: c.ink }}
        >
          {plain(shown.none ?? 'SoundTap')}
        </Voltra.Text>
      </Voltra.ZStack>
    );
  }
  // iOS hands the date over as a number, though Voltra calls it a Date.
  return draw({ drawn: heldAt(drawn, Number(env.date)), speaker, shown, c, lifted, tinted });
}
