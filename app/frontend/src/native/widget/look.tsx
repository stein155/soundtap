// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { FlexWidget, TextWidget, type WidgetRepresentation } from 'react-native-android-widget';
import type { TranslateFn } from '../../lib/i18n';
import { dark, light } from '../../ui/palette';
import type { Covers } from './covers';
import { PlayerBar, SpeakerBar } from './bar';
import { BAR, EDGE, FONT, RADIUS, TAP, hex, ink, type Look } from './parts';
import { PresetList } from './presetList';
import type { WidgetView } from './view';

// How the widgets look: the app's own preset list and bar at the bottom. Android draws them
// outside the app, from a picture the library makes of its few elements, so the app's
// components cannot be in there.

const frame = { width: 'match_parent', height: 'match_parent', borderRadius: RADIUS } as const;

// The bar at the bottom: the player while something plays, else the speaker.
function Bar({ small, ...look }: Look & { readonly small: boolean }): ReactElement {
  return look.view.playing ? (
    <PlayerBar {...look} small={small} />
  ) : (
    <SpeakerBar {...look} small={small} />
  );
}

function Large(look: Look): ReactElement {
  const { c, view } = look;
  return (
    <FlexWidget style={{ ...frame, backgroundColor: ink(c.surface) }}>
      <PresetList {...look} />
      {!view.playing && (
        <FlexWidget
          style={{ width: 'match_parent', height: 1, backgroundColor: ink(c.borderStrong) }}
        />
      )}
      <FlexWidget style={{ width: 'match_parent', height: BAR }}>
        <Bar {...look} small={false} />
      </FlexWidget>
    </FlexWidget>
  );
}

function Small(look: Look): ReactElement {
  const { c } = look;
  return (
    <FlexWidget style={{ ...frame, backgroundColor: ink(c.surface) }}>
      <Bar {...look} small />
    </FlexWidget>
  );
}

// The app has not found a speaker yet: a tap opens it.
function NoSpeaker({ text, c }: { readonly text: string; readonly c: typeof light }): ReactElement {
  return (
    <FlexWidget
      clickAction={TAP.app}
      accessibilityLabel={text}
      style={{
        ...frame,
        paddingHorizontal: EDGE,
        alignItems: 'center',
        justifyContent: 'center',
        backgroundColor: ink(c.surface),
      }}
    >
      <TextWidget
        text={text}
        style={{ fontSize: 14, fontFamily: FONT.bold, textAlign: 'center', color: hex(c.ink) }}
      />
    </FlexWidget>
  );
}

// Both themes: Android shows the one the phone is in.
const inBoth = (
  draw: (theme: { c: typeof light; lifted: boolean }) => ReactElement
): WidgetRepresentation => ({
  light: draw({ c: light, lifted: false }),
  dark: draw({ c: dark, lifted: true }),
});

export const drawNoSpeaker = (text: string): WidgetRepresentation =>
  inBoth(({ c }) => <NoSpeaker text={text} c={c} />);

export const drawWidget = (
  view: WidgetView,
  how: { t: TranslateFn; covers: Covers; small: boolean; height: number }
): WidgetRepresentation => {
  const { small, ...rest } = how;
  const Drawn = small ? Small : Large;
  return inBoth((theme) => <Drawn view={view} {...rest} {...theme} />);
};
