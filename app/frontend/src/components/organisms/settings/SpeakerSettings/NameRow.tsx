// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { TextField } from '../../../atoms/TextField';
import { LabeledField } from '../../../molecules/LabeledField';
import { fitName, NAME_MAX_LENGTH } from '../../../../lib/limits';

// The speaker's name on a page of its own: the label above the field, Save at the bottom.
export function NameRow({
  label,
  value,
  placeholder,
  onChange,
}: {
  readonly label: string;
  readonly value: string;
  readonly placeholder: string;
  readonly onChange: (name: string) => void;
}): ReactElement {
  return (
    <LabeledField id="speaker-name" label={label} lead>
      <TextField
        id="speaker-name"
        value={value}
        onChangeText={(text) => onChange(fitName(text))}
        placeholder={placeholder}
        maxLength={NAME_MAX_LENGTH}
        autoComplete="off"
      />
    </LabeledField>
  );
}
