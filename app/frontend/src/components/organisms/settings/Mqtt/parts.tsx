// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { TextField } from '../../../atoms/TextField';
import { LabeledField } from '../../../molecules/LabeledField';
import { SetMenu } from '../../../molecules/SetMenu';
import { DEFAULT_PORT, DEFAULT_TLS_PORT, type MqttForm } from '../../../../hooks/useHouseholdMqtt';
import { paragraph } from '../../../../ui/roles';
import { asDiv, color, gutter, inheritFont, leading, weight } from '../../../../ui/tokens';

const s = StyleSheet.create({
  panel: { ...asDiv, paddingTop: 20, paddingHorizontal: gutter, paddingBottom: 24 },
  eyebrow: {
    ...inheritFont,
    marginBottom: 8,
    fontSize: 12,
    ...weight(600),
    letterSpacing: 1.7,
    textTransform: 'uppercase',
    color: color.ink3,
  },
  title: {
    ...inheritFont,
    fontSize: 24,
    ...weight(600),
    letterSpacing: -0.4,
    color: color.ink,
  },
  lead: {
    ...inheritFont,
    marginTop: 8,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink3,
  },
  fields: { ...asDiv, gap: 14, marginTop: 22 },
});

// One step of the set-up, or the advanced page: a white panel with which step it is, what
// it asks and why, and its fields.
export function StepPanel({
  eyebrow,
  title,
  lead,
  children,
}: {
  readonly eyebrow?: string | undefined;
  readonly title: string;
  readonly lead?: string | undefined;
  readonly children?: ReactNode;
}): ReactElement {
  return (
    <SetMenu>
      <View style={s.panel}>
        {Boolean(eyebrow) && <Text style={s.eyebrow}>{eyebrow}</Text>}
        <Text role="heading" aria-level={2} style={s.title}>
          {title}
        </Text>
        {Boolean(lead) && (
          <Text {...paragraph} style={s.lead}>
            {lead}
          </Text>
        )}
        {Boolean(children) && <View style={s.fields}>{children}</View>}
      </View>
    </SetMenu>
  );
}

// A port is a whole number from 1 to 65535; empty means the default.
export function portOK(raw: string): boolean {
  const port = raw.trim();
  return port === '' || (/^\d+$/u.test(port) && Number(port) >= 1 && Number(port) <= 65535);
}

// The broker as host:port, the port the speaker uses when the field is empty included.
export function brokerAddress(form: MqttForm): string {
  const port = form.port.trim() || String(form.tls ? DEFAULT_TLS_PORT : DEFAULT_PORT);
  return `${form.host.trim()}:${port}`;
}

type TextKey = 'host' | 'port' | 'username' | 'discoveryPrefix';

// One of the form's text fields, its label above it. Hosts, user names and prefixes are
// exact: the phone keyboard must not "fix" them.
export function TextRow({
  form,
  onChange,
  field,
  label,
  placeholder,
}: {
  readonly form: MqttForm;
  readonly onChange: (form: MqttForm) => void;
  readonly field: TextKey;
  readonly label: string;
  readonly placeholder?: string | undefined;
}): ReactElement {
  return (
    <LabeledField id={`mq-${field}`} label={label}>
      <TextField
        id={`mq-${field}`}
        value={form[field]}
        onChangeText={(text) => onChange({ ...form, [field]: text })}
        placeholder={placeholder}
        inputMode={field === 'port' ? 'numeric' : undefined}
        autoComplete="off"
        exact
      />
    </LabeledField>
  );
}
