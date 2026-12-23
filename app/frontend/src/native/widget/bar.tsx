// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { FlexWidget, SvgWidget, TextWidget } from 'react-native-android-widget';
import { playbackIcons } from '../../components/atoms/Icon/playback';
import { settingsIcons } from '../../components/atoms/Icon/settings';
import { sourcesIcons } from '../../components/atoms/Icon/sources';
import type { IconSpec } from '../../components/atoms/Icon/svg';
import { modelText } from './modelText';
import { Cover, EDGE, FONT, RADIUS, Ring, TAP, hex, ink, type Look } from './parts';
import { iconText } from './svgText';

// The widget's one bar. While something plays it is the app's player: the artwork, what plays
// and on which speaker, on the station's own colour. Else it is the app's speaker bar.

type BarLook = Look & { readonly small: boolean };

const ART = 38;
// The small widget is only the bar: where Android gives it more height, its picture grows.
const artSize = ({ small, height }: BarLook) =>
  small ? Math.max(ART, Math.min(56, height - 24)) : ART;

const row = {
  width: 'match_parent',
  height: 'match_parent',
  flexDirection: 'row',
  alignItems: 'center',
  paddingLeft: EDGE,
} as const;

// The bar ends where the widget does, and has its corners there.
const corners = (small: boolean) => ({
  borderBottomLeftRadius: RADIUS,
  borderBottomRightRadius: RADIUS,
  ...(small ? { borderTopLeftRadius: RADIUS, borderTopRightRadius: RADIUS } : {}),
});

// A colour made darker, so white text reads on it.
export function darker(colour: string, part: number): string {
  const parts = [1, 3, 5].map((at) => Math.round(parseInt(colour.slice(at, at + 2), 16) * part));
  return `#${parts.map((v) => v.toString(16).padStart(2, '0')).join('')}`;
}

function Lines({
  title,
  line,
  colours,
}: {
  readonly title: string;
  readonly line: string;
  readonly colours: readonly [string, string];
}): ReactElement {
  return (
    <FlexWidget
      clickAction={TAP.app}
      accessibilityLabel={`${title}, ${line}`}
      style={{ flex: 1, height: 'match_parent', marginLeft: 12, justifyContent: 'center' }}
    >
      <TextWidget
        text={title}
        maxLines={1}
        truncate="END"
        style={{ fontSize: 14, fontFamily: FONT.bold, color: hex(colours[0]) }}
      />
      <TextWidget
        text={line}
        maxLines={1}
        truncate="END"
        style={{ fontSize: 12, fontFamily: FONT.regular, color: hex(colours[1]) }}
      />
    </FlexWidget>
  );
}

function Button({
  action,
  label,
  icon,
  colour,
  size,
}: {
  readonly action: string;
  readonly label: string;
  readonly icon: IconSpec;
  readonly colour: string;
  readonly size: number;
}): ReactElement {
  return (
    <FlexWidget
      clickAction={action}
      accessibilityLabel={label}
      style={{
        width: 48,
        height: 'match_parent',
        alignItems: 'center',
        justifyContent: 'center',
      }}
    >
      <SvgWidget svg={iconText(icon, colour)} style={{ width: size, height: size }} />
    </FlexWidget>
  );
}

const BUTTON = {
  stop: { icon: playbackIcons.stop, label: 'stop' },
  pause: { icon: playbackIcons.pause, label: 'pause' },
  resume: { icon: playbackIcons.play, label: 'play' },
} as const;
const INPUT = {
  bluetooth: sourcesIcons.bluetooth,
  tv: sourcesIcons.tv,
  aux: playbackIcons.volume,
};

// The player's picture: the artwork, an input's glyph, or the spinner while it starts.
function Art({ size, ...look }: Look & { readonly size: number }): ReactElement {
  const { view, c, covers } = look;
  const { input } = view;
  if (view.state !== 'starting' && input === null)
    return (
      <Cover
        size={size}
        radius={4}
        mark={view.mark}
        colour={view.markColor}
        data={covers.get(view.art ?? '')}
      />
    );
  const glyph = Math.round(size * 0.5);
  return (
    <FlexWidget
      style={{
        width: size,
        height: size,
        borderRadius: 4,
        alignItems: 'center',
        justifyContent: 'center',
        backgroundColor: ink(input === null ? c.logoPlate : c.surface2),
      }}
    >
      {input === null ? (
        <Ring size={glyph} colour="#111111" track="#bdb9b3" />
      ) : (
        <SvgWidget svg={iconText(INPUT[input], c.ink2)} style={{ width: glyph, height: glyph }} />
      )}
    </FlexWidget>
  );
}

export function PlayerBar(look: BarLook): ReactElement {
  const { view, t, small } = look;
  const line = view.state === 'starting' ? t('connecting') : view.line;
  const button = view.button === null ? null : BUTTON[view.button];
  return (
    <FlexWidget
      style={{
        ...row,
        ...corners(small),
        backgroundGradient: {
          from: ink(darker(view.markColor, 0.4)),
          to: ink(darker(view.markColor, 0.52)),
          orientation: 'LEFT_RIGHT',
        },
      }}
    >
      <Art {...look} size={artSize(look)} />
      <Lines
        title={view.title}
        line={[view.speakerName, line].filter(Boolean).join(' · ')}
        colours={['#ffffff', '#ececec']}
      />
      {button !== null && (
        <Button
          action={TAP.button}
          label={t(button.label)}
          icon={button.icon}
          colour="#ffffff"
          size={24}
        />
      )}
    </FlexWidget>
  );
}

// The speaker's drawing on its disc (molecules/ModelArt).
function Speaker({ size, view, c, lifted }: Look & { readonly size: number }): ReactElement {
  const box = { width: size, height: size };
  const drawing = Math.round(size * 0.74);
  return (
    <FlexWidget
      style={{
        ...box,
        borderRadius: size / 2,
        alignItems: 'center',
        justifyContent: 'center',
        backgroundColor: ink(lifted ? '#3a3a3e' : c.surface2),
        ...(lifted ? { borderWidth: 1, borderColor: ink('rgba(255, 255, 255, 0.16)') } : {}),
      }}
    >
      <SvgWidget svg={modelText(view.model, lifted)} style={{ width: drawing, height: drawing }} />
    </FlexWidget>
  );
}

export function SpeakerBar(look: BarLook): ReactElement {
  const { view, t, c, small } = look;
  return (
    <FlexWidget style={{ ...row, ...corners(small), backgroundColor: ink(c.surface) }}>
      <Speaker {...look} size={artSize(look)} />
      <Lines
        title={view.speakerName}
        line={view.offline ? t('offline') : view.line}
        colours={[c.ink, c.ink3]}
      />
      <Button
        action={TAP.refresh}
        label={t('offlineRetry')}
        icon={settingsIcons.refresh}
        colour={c.ink}
        size={20}
      />
    </FlexWidget>
  );
}
