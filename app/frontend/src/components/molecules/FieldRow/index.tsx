// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { asDiv, asTextBlock, color, gutter, inheritFont, wrapAnywhere } from '../../../ui/tokens';
import { FieldLabel } from '../LabeledField/FieldLabel';
import { useAfterRow } from '../SetMenu';

interface Props {
  readonly label: string;
  // The id of the control the label names; omit for a read-only value.
  readonly htmlFor?: string;
  // `value` lays the row out as a label and a right-aligned value or small control
  // (a time, a select, "Connected"); the default gives an input the remaining width.
  readonly layout?: 'input' | 'value';
  // The label takes the free width (a town name with a "Change" button beside it).
  readonly wideLabel?: boolean;
  readonly children?: ReactNode;
}

const s = StyleSheet.create({
  // One row of a FieldCard, inside the page's side gutter.
  row: {
    ...asDiv,
    position: 'relative',
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    minHeight: 59,
    paddingVertical: 8,
    paddingHorizontal: gutter,
  },
  value: { justifyContent: 'space-between', fontSize: 14 },
  // Every row after the first gets a full-width line above it, as Stockholm's settings
  // rows.
  line: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    height: 1,
    backgroundColor: color.border,
  },
  label: {
    ...asTextBlock,
    ...inheritFont,
    flexGrow: 0,
    flexShrink: 0,
    flexBasis: 96,
    fontSize: 14,
    // A name in black, its value in grey: every name/value row reads the same.
    color: color.ink,
  },
  wide: { flexGrow: 1, flexShrink: 1, flexBasis: '0%' },
  shown: {
    ...asTextBlock,
    ...inheritFont,
    ...wrapAnywhere,
    fontSize: 14,
    minWidth: 0,
    textAlign: 'right',
    color: color.ink3,
  },
});

// One row inside a FieldCard.
export function FieldRow({
  label,
  htmlFor,
  layout = 'input',
  wideLabel = false,
  children,
}: Props): ReactElement {
  const after = useAfterRow();
  const labelStyle = [s.label, wideLabel && s.wide];
  return (
    <View style={[s.row, layout === 'value' && s.value]}>
      {after && <View style={s.line} />}
      {htmlFor === undefined ? (
        <Text style={labelStyle}>{label}</Text>
      ) : (
        <FieldLabel htmlFor={htmlFor} style={labelStyle}>
          {label}
        </FieldLabel>
      )}
      {layout === 'value' && typeof children === 'string' ? (
        <Text style={s.shown}>{children}</Text>
      ) : (
        children
      )}
    </View>
  );
}
