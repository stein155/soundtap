// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { Hint } from '../../atoms/Hint';
import { asDiv, asTextBlock, color, fieldLead, inheritFont, weight } from '../../../ui/tokens';
import { FieldLabel } from './FieldLabel';

const s = StyleSheet.create({
  field: { ...asDiv, flexDirection: 'column', gap: 8 },
  // The design's field label: small capitals in grey.
  label: {
    ...asTextBlock,
    ...inheritFont,
    fontSize: 12,
    ...weight(700),
    letterSpacing: 0.5,
    textTransform: 'uppercase',
    color: color.ink3,
  },
});

// A form field as Stockholm lays it out: the label above the control, any error below it.
export function LabeledField({
  id,
  label,
  error,
  lead = false,
  children,
}: {
  readonly id: string;
  readonly label: string;
  readonly error?: string | null;
  // The field is the whole page: it stands off the title above it.
  readonly lead?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={[s.field, lead && fieldLead]}>
      <FieldLabel htmlFor={id} style={s.label}>
        {label}
      </FieldLabel>
      {children}
      {Boolean(error) && (
        <Hint error role="alert">
          {error}
        </Hint>
      )}
    </View>
  );
}
