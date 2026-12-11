// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { useI18n } from '../../../../lib/i18n';
import { Icon } from '../../../atoms/Icon';
import { TextField } from '../../../atoms/TextField';
import { CheckRow } from '../../../molecules/CheckRow';
import { LabeledField } from '../../../molecules/LabeledField';
import { SelectField } from '../../../molecules/SelectField';
import { StyleSheet, View } from 'react-native';
import { Tap } from '../../../../ui/Tap';
import { asDiv, color } from '../../../../ui/tokens';
import { UnderField } from './parts';
import { badSsid, SSID_MAX_LENGTH, type Security } from './useWifiJoin';

// A password field with its eye inside it, on the right (the first-run page).
const s = StyleSheet.create({
  reveal: { ...asDiv },
  eye: {
    ...asDiv,
    position: 'absolute',
    top: '50%',
    right: 2,
    width: 44,
    height: 44,
    marginTop: -22,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'pointer',
  },
});

export function ManualFields({
  ssid,
  onSsid,
  security,
  onSecurity,
}: {
  readonly ssid: string;
  readonly onSsid: (ssid: string) => void;
  readonly security: Security;
  readonly onSecurity: (security: Security) => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <LabeledField
        id="wifi-ssid"
        label={t('wifiNetwork')}
        error={badSsid(ssid) ? t('wifiSsidLength') : null}
      >
        <TextField
          id="wifi-ssid"
          value={ssid}
          onChangeText={(text) => onSsid(text)}
          placeholder={`*${t('requiredField')}`}
          maxLength={SSID_MAX_LENGTH}
          autoComplete="off"
        />
      </LabeledField>
      <LabeledField id="wifi-security" label={t('wifiSecurityType')}>
        <SelectField
          id="wifi-security"
          label={t('wifiSecurityType')}
          value={security}
          options={[
            { value: 'none', label: t('wifiSecurityNone') },
            { value: 'wpa_or_wpa2', label: 'WPA / WPA2' },
            { value: 'wep', label: 'WEP' },
          ]}
          onChange={onSecurity}
        />
      </LabeledField>
    </>
  );
}

// Stockholm ticks "Show password": a Wi-Fi password is long and typed on a phone.
// label: the field's name where the page already says what it is for (the join sheet).
// eye: an eye inside the field shows and hides it instead, hidden to start (the first-run
// page, as drawn). wep: the password is a WEP key, and the length hint says what one is.
export function PasswordField({
  value,
  onChange,
  tooShort,
  label,
  eye = false,
  wep = false,
}: {
  readonly value: string;
  readonly onChange: (password: string) => void;
  readonly tooShort: boolean;
  readonly label?: string;
  readonly eye?: boolean | undefined;
  readonly wep?: boolean | undefined;
}): ReactElement {
  const { t } = useI18n();
  const [shown, setShown] = useState(!eye);
  const Eye = shown ? Icon.eyeOff : Icon.eye;
  const field = (
    <TextField
      id="wifi-pw"
      padRight={eye ? 52 : undefined}
      secure={!shown}
      value={value}
      onChangeText={(text) => onChange(text)}
      autoComplete="off"
      exact
    />
  );
  return (
    <>
      <LabeledField
        id="wifi-pw"
        label={label ?? t('wifiPassword')}
        error={tooShort ? t(wep ? 'wifiWepKeyLength' : 'wifiPasswordLength') : null}
      >
        {eye ? (
          <View style={s.reveal}>
            {field}
            <Tap
              label={t('showPw')}
              pressed={shown}
              keepFocus
              onPress={() => setShown((v) => !v)}
              style={s.eye}
            >
              <Eye
                width={20}
                height={20}
                style={{ display: 'block', color: shown ? color.ink : color.ink3 }}
              />
            </Tap>
          </View>
        ) : (
          field
        )}
      </LabeledField>
      {!eye && (
        <UnderField>
          <CheckRow on={shown} title={t('showPw')} onToggle={() => setShown((v) => !v)} />
        </UnderField>
      )}
    </>
  );
}
