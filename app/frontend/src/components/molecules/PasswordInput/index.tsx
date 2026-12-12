// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Platform, StyleSheet, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { TextField } from '../../atoms/TextField';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, currentColour, fadeColours, radius } from '../../../ui/tokens';

interface Props {
  readonly id: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly placeholder?: string;
  readonly autoComplete?: 'off' | 'new-password';
}

// The eye sits inside the field on its right, a finger's size, as on the first-run page.
const EYE = 44;

const s = StyleSheet.create({
  wrap: { ...asDiv, position: 'relative' },
  toggle: {
    ...asDiv,
    position: 'absolute',
    top: '50%',
    right: 2,
    width: EYE,
    height: EYE,
    marginTop: -EYE / 2,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radius,
    ...currentColour(color.ink3),
    cursor: 'pointer',
    ...fadeColours,
  },
  shown: currentColour(color.accent),
  hovered: { ...currentColour(color.ink), backgroundColor: color.surface3 },
});

// A password field with a show/hide eye inside it, in a LabeledField.
export function PasswordInput({
  id,
  value,
  onChange,
  placeholder,
  autoComplete = 'off',
}: Props): ReactElement {
  const { t } = useI18n();
  const [visible, setVisible] = useState(false);
  const Eye = visible ? Icon.eyeOff : Icon.eye;
  // The web takes the icon's colour from the button (which a pointer over it changes);
  // the app gives it.
  const tint = visible ? color.accent : color.ink3;
  const iconColour = Platform.OS === 'web' ? undefined : tint;
  return (
    <View style={s.wrap}>
      <TextField
        id={id}
        padRight={EYE + 8}
        secure={!visible}
        value={value}
        onChangeText={onChange}
        placeholder={placeholder}
        autoComplete={autoComplete}
        exact
      />
      <Tap
        label={t('showPw')}
        pressed={visible}
        keepFocus
        onPress={() => setVisible((v) => !v)}
        style={[s.toggle, visible && s.shown]}
        hoveredStyle={s.hovered}
      >
        <Eye width={20} height={20} style={{ display: 'block', color: iconColour }} />
      </Tap>
    </View>
  );
}
