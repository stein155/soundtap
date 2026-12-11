// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useRadioKeys } from '../../../hooks/useRadioKeys';
import { Icon } from '../../atoms/Icon';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, weight } from '../../../ui/tokens';
import { SetMenu } from '../SetMenu';
import { row } from '../SetItem/styles';

export interface ChoiceOption<V extends string> {
  value: V;
  label: string;
  // A picture before the name (a speaker's drawing), or a plain glyph (a signal).
  art?: ReactNode;
  glyph?: ReactNode;
  // What goes with the name on the right (a lock).
  trail?: ReactNode;
}

interface Props<V extends string> {
  readonly label: string;
  readonly value: V;
  readonly options: ChoiceOption<V>[];
  readonly onChange: (value: V) => void;
  // The grey bar above the rows.
  readonly title?: string | undefined;
  // The chosen row marked as a pick of things (a partner, a network): a bar at its edge
  // and a filled tick; without it a plain tick, as a setting's value (a language).
  readonly marked?: boolean;
  readonly disabled?: boolean;
  // Rows a little taller than a settings row (the first-run page's networks).
  readonly tall?: boolean;
}

const s = StyleSheet.create({
  // A choice keeps its height with the hairline above it, as the design's language list; a
  // tall one has the line on top of its height.
  after: { minHeight: 51 },
  tall: { minHeight: 54 },
  // A pick of things has a bar at the edge of the chosen one.
  marked: { boxShadow: `inset 3px 0 0 ${color.ink}` },
  // A speaker's drawing is a size smaller here than on a settings row.
  art: { width: 40, height: 40 },
  chosen: { ...weight(600), color: color.ink },
  trail: { ...asDiv, flexShrink: 0, flexDirection: 'row', alignItems: 'center', color: color.ink3 },
  // The chosen thing's filled tick.
  mark: {
    ...asDiv,
    width: 22,
    height: 22,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: '50%',
    backgroundColor: color.accentFill,
  },
  tick: { ...asDiv },
});

// What says a row is the chosen one: a filled tick for a pick of things, else a plain tick.
function Sign({
  on,
  marked,
}: {
  readonly on: boolean;
  readonly marked: boolean;
}): ReactElement | null {
  if (!on) return null;
  return marked ? (
    <View aria-hidden style={s.mark}>
      <Icon.check
        width={12}
        height={12}
        strokeWidth={3}
        style={{ display: 'block', color: color.onAccentFill }}
      />
    </View>
  ) : (
    <View aria-hidden style={s.tick}>
      <Icon.check width={18} height={18} style={{ display: 'block', color: color.accent }} />
    </View>
  );
}

// A pick-one list as a page of rows, the chosen one ticked (Sonos and iOS style), in place
// of a dropdown.
export function ChoiceList<V extends string>({
  label,
  value,
  options,
  onChange,
  title,
  marked = false,
  disabled,
  tall = false,
}: Props<V>): ReactElement {
  const keys = useRadioKeys(
    options.length,
    options.findIndex((o) => o.value === value),
    (i) => {
      const picked = options[i];
      if (picked) onChange(picked.value);
    }
  );
  return (
    // The focus is on the checked radio inside (roving tabindex), not on the group, so the
    // radios take the keys.
    <View role="radiogroup" aria-label={label} style={asDiv}>
      <SetMenu title={title}>
        {options.map((o, i) => {
          const on = o.value === value;
          return (
            <Tap
              key={o.value}
              role="radio"
              checked={on}
              tabIndex={keys.tabIndex(i)}
              onKeyDown={keys.onKeyDown}
              disabled={disabled}
              onPress={() => onChange(o.value)}
              style={[
                row.row,
                i > 0 && s.after,
                tall && s.tall,
                marked && on && s.marked,
                disabled === true && row.disabled,
              ]}
              hoveredStyle={row.hovered}
            >
              {Boolean(o.art) && (
                <View aria-hidden style={[row.art, s.art]}>
                  <View style={row.drawing}>{o.art}</View>
                </View>
              )}
              {Boolean(o.glyph) && (
                <View aria-hidden style={row.icon}>
                  {o.glyph}
                </View>
              )}
              <View style={row.text}>
                <Text numberOfLines={1} style={[row.label, row.alone, on && s.chosen]}>
                  {o.label}
                </Text>
              </View>
              {Boolean(o.trail) && <View style={s.trail}>{o.trail}</View>}
              <Sign on={on} marked={marked} />
            </Tap>
          );
        })}
      </SetMenu>
    </View>
  );
}
