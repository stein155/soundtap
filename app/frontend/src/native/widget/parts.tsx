// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import {
  FlexWidget,
  ImageWidget,
  OverlapWidget,
  SvgWidget,
  TextWidget,
  type ColorProp,
  type HexColor,
  type ImageWidgetSource,
} from 'react-native-android-widget';
import type { TranslateFn } from '../../lib/i18n';
import type { light } from '../../ui/palette';
import type { Covers } from './covers';
import type { WidgetView } from './view';

// What the widgets' parts share.

// What a tap says it was on (handler.ts). OPEN_APP is the library's own.
export const TAP = {
  preset: 'PRESET',
  button: 'BUTTON',
  refresh: 'REFRESH',
  app: 'OPEN_APP',
} as const;

export interface Look {
  readonly view: WidgetView;
  readonly t: TranslateFn;
  readonly covers: Covers;
  // How high Android made the widget, in dp.
  readonly height: number;
  readonly c: typeof light;
  // On the dark theme the speaker's drawing is lifted (molecules/ModelArt).
  readonly lifted: boolean;
}

// eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- every colour of the palette is a hex or an rgba() one
export const ink = (value: string): ColorProp => value as ColorProp;
// eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- a text colour is always one of the palette's hex colours, never an rgba() one
export const hex = (value: string): HexColor => value as HexColor;

export const FONT = {
  regular: 'Montserrat_400Regular',
  medium: 'Montserrat_500Medium',
  bold: 'Montserrat_700Bold',
};
// Android rounds a widget this far itself since Android 12, whatever a widget asks for.
export const RADIUS = 16;
// The room at the left and right edge, as the app's lists have.
export const EDGE = 16;
export const BAR = 58;

// A picture over its lettermark, which shows until the picture is there.
export function Cover({
  size,
  radius,
  mark,
  colour,
  data,
}: {
  readonly size: number;
  readonly radius: number;
  readonly mark: string;
  readonly colour: string;
  readonly data: string | undefined;
}): ReactElement {
  const box = { width: size, height: size, borderRadius: radius };
  return (
    <OverlapWidget style={box}>
      <FlexWidget
        style={{
          ...box,
          alignItems: 'center',
          justifyContent: 'center',
          backgroundColor: ink(colour),
        }}
      >
        <TextWidget
          text={mark}
          allowFontScaling={false}
          style={{ fontSize: Math.round(size * 0.4), fontFamily: FONT.bold, color: '#ffffff' }}
        />
      </FlexWidget>
      {data !== undefined && (
        <ImageWidget
          // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- covers.ts keeps only data: pictures
          image={data as ImageWidgetSource}
          imageWidth={size}
          imageHeight={size}
          radius={radius}
        />
      )}
    </OverlapWidget>
  );
}

// The app's spinner, standing still: a widget is a picture.
export function Ring({
  size,
  colour,
  track,
}: {
  readonly size: number;
  readonly colour: string;
  readonly track: string;
}): ReactElement {
  return (
    <SvgWidget
      svg={`<svg viewBox="0 0 24 24" fill="none" stroke-width="3"><circle cx="12" cy="12" r="10" stroke="${track}"/><path d="M12 2a10 10 0 0 1 10 10" stroke="${colour}" stroke-linecap="round"/></svg>`}
      style={{ width: size, height: size }}
    />
  );
}
