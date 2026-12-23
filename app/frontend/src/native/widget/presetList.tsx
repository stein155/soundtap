// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { FlexWidget, SvgWidget, TextWidget } from 'react-native-android-widget';
import { initials, stationColor } from '../../lib/artwork';
import { Cover, EDGE, FONT, Ring, TAP, hex, ink, type Look } from './parts';

// The six presets as the app lists them, in two columns: 1 to 3, and 4 to 6 beside them.

const COVER = 30;
const NONE = '#ffffff00';
type Slot = Look & { readonly index: number };

// The app's equalizer, standing still.
const bars = (colour: string) =>
  `<svg viewBox="0 0 21 10" width="21" height="10" fill="${colour}"><rect y="4" width="3" height="6" rx="1.5"/><rect x="6" width="3" height="10" rx="1.5"/><rect x="12" y="6" width="3" height="4" rx="1.5"/><rect x="18" y="2" width="3" height="8" rx="1.5"/></svg>`;

// What a preset that plays or starts has at its right.
function Mark({ view, c }: Look): ReactElement {
  return (
    <FlexWidget style={{ marginLeft: 6 }}>
      {view.state === 'starting' ? (
        <Ring size={16} colour={c.ink} track={c.borderStrong} />
      ) : (
        <SvgWidget svg={bars(c.ink)} style={{ width: 21, height: 10 }} />
      )}
    </FlexWidget>
  );
}

function Empty({ c }: Look): ReactElement {
  return (
    <FlexWidget
      style={{
        width: COVER,
        height: COVER,
        borderRadius: 6,
        borderWidth: 1.5,
        borderColor: ink(c.borderStrong),
      }}
    />
  );
}

function Row({ index, ...look }: Slot): ReactElement {
  const { view, t, c, covers } = look;
  const preset = view.presets[index] ?? null;
  const on = view.active === index && view.state !== 'idle';
  return (
    <FlexWidget
      style={{ flex: 1, width: 'match_parent', flexDirection: 'row', alignItems: 'center' }}
    >
      <FlexWidget
        style={{
          width: 3,
          height: 'match_parent',
          marginVertical: 5,
          backgroundColor: ink(on ? c.ink : NONE),
        }}
      />
      <TextWidget
        text={String(index + 1)}
        allowFontScaling={false}
        style={{
          width: 12,
          marginLeft: EDGE - 4,
          marginRight: 8,
          fontSize: 14,
          fontFamily: FONT.regular,
          textAlign: 'center',
          color: hex(c.ink),
        }}
      />
      {preset === null ? (
        <Empty {...look} />
      ) : (
        <Cover
          size={COVER}
          radius={6}
          mark={initials(preset.name)}
          colour={stationColor(preset.name)}
          data={covers.get(preset.logo ?? '')}
        />
      )}
      <FlexWidget style={{ flex: 1, marginLeft: 9 }}>
        <TextWidget
          text={preset?.name ?? t('presetOpen')}
          maxLines={2}
          truncate="END"
          style={{
            fontSize: 12,
            fontFamily: on ? FONT.bold : FONT.medium,
            color: hex(preset === null ? c.ink3 : c.ink),
          }}
        />
      </FlexWidget>
      {on && <Mark {...look} />}
    </FlexWidget>
  );
}

function Preset({ index, ...look }: Slot): ReactElement {
  const name = look.view.presets[index]?.name;
  const tap =
    name === undefined
      ? {}
      : {
          clickAction: TAP.preset,
          clickActionData: { index },
          accessibilityLabel: `${index + 1}, ${name}`,
        };
  return (
    <FlexWidget
      {...tap}
      // No width of its own, or the longer name makes its column the wider one.
      style={{ flex: 1, width: 0, height: 'match_parent', paddingRight: 8 }}
    >
      <FlexWidget
        style={{
          width: 'match_parent',
          height: 1,
          marginLeft: EDGE,
          backgroundColor: ink(index % 3 === 0 ? NONE : look.c.border),
        }}
      />
      <Row {...look} index={index} />
    </FlexWidget>
  );
}

export function PresetList(look: Look): ReactElement {
  return (
    <FlexWidget
      style={{
        flex: 1,
        width: 'match_parent',
        paddingTop: 8,
        paddingBottom: 7,
        paddingRight: 8,
      }}
    >
      {[0, 1, 2].map((row) => (
        <FlexWidget key={row} style={{ flex: 1, width: 'match_parent', flexDirection: 'row' }}>
          <Preset {...look} index={row} />
          <Preset {...look} index={row + 3} />
        </FlexWidget>
      ))}
    </FlexWidget>
  );
}
