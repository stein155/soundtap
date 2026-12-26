// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useRadioKeys } from '../../../hooks/useRadioKeys';
import { ChosenEdge } from '../../../ui/ChosenEdge';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, inheritFont, radius, weight } from '../../../ui/tokens';

interface Props<V> {
  readonly label: string;
  readonly value: V;
  readonly options: { value: V; label: string }[];
  readonly onChange: (value: V) => void;
}

// The design's segmented choice: equal halves in a grey track, the chosen one filled in ink.
const s = StyleSheet.create({
  track: {
    ...asDiv,
    flexDirection: 'row',
    gap: 3,
    padding: 3,
    borderRadius: radius,
    backgroundColor: color.surface2,
  },
  segment: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    minHeight: 40,
    paddingVertical: 6,
    paddingHorizontal: 10,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 5,
    cursor: 'pointer',
    // Each one positioned, for the chosen one's edge (ui/ChosenEdge) and an even paint order.
    position: 'relative',
  },
  chosen: { backgroundColor: color.accentFill },
  label: { ...inheritFont, fontSize: 14, ...weight(600), color: color.ink2, textAlign: 'center' },
  chosenLabel: { color: color.onAccentFill },
});

// A small inline choice between a few values (12h / 24h).
export function SegmentedControl<V>({ label, value, options, onChange }: Props<V>): ReactElement {
  const keys = useRadioKeys(
    options.length,
    options.findIndex((o) => o.value === value),
    (i) => {
      const picked = options[i];
      if (picked) onChange(picked.value);
    }
  );
  return (
    <View role="radiogroup" aria-label={label} style={s.track}>
      {options.map((o, i) => {
        const on = o.value === value;
        return (
          <Tap
            key={o.label}
            role="radio"
            checked={on}
            tabIndex={keys.tabIndex(i)}
            onKeyDown={keys.onKeyDown}
            onPress={() => onChange(o.value)}
            style={[s.segment, on && s.chosen]}
          >
            {on && <ChosenEdge radius={5} />}
            <Text style={[s.label, on && s.chosenLabel]}>{o.label}</Text>
          </Tap>
        );
      })}
    </View>
  );
}
