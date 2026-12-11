// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Icon } from '../../../atoms/Icon';
import { Spinner } from '../../../atoms/Spinner';
import { Frame } from '../../../molecules/SaveBar';
import { LabeledField } from '../../../molecules/LabeledField';
import { PasswordInput } from '../../../molecules/PasswordInput';
import { SetSwitch } from '../../../molecules/SetItem';
import {
  DEFAULT_PORT,
  DEFAULT_TLS_PORT,
  type HouseholdMqtt,
  type MqttForm,
} from '../../../../hooks/useHouseholdMqtt';
import { useI18n } from '../../../../lib/i18n';
import { asDiv, bleed, color, inheritFont, leading, weight } from '../../../../ui/tokens';
import { LIVE } from '../BluetoothSettings/parts';
import { StepPanel, TextRow, brokerAddress, portOK } from './parts';
import type { ConnectPhase } from './useConnect';

const STEPS = 3;

// What the password field shows while a password is stored but not sent back.
const STORED_PASSWORD_MASK = '••••••••';

const s = StyleSheet.create({
  pair: { ...asDiv, flexDirection: 'row', gap: 10 },
  host: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  port: { ...asDiv, width: 96, flexShrink: 0 },
  // The TLS switch across the panel's width, under a hairline, as a row of its own.
  tls: {
    ...asDiv,
    marginTop: 2,
    marginHorizontal: bleed,
    borderTopWidth: 1,
    borderStyle: 'solid',
    borderColor: color.border,
  },
  half: { flexGrow: 1, flexShrink: 1, flexBasis: '0%' },
  outcome: { ...asDiv, flexDirection: 'row', gap: 14 },
  busy: { ...asDiv, minHeight: 44, flexDirection: 'row', alignItems: 'center', gap: 12 },
  busyText: { ...inheritFont, fontSize: 15, color: color.ink },
  tile: {
    ...asDiv,
    width: 44,
    height: 44,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 7,
    backgroundColor: color.surface2,
  },
  text: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  head: { ...inheritFont, fontSize: 15, ...weight(600), color: color.ink },
  sub: {
    ...inheritFont,
    marginTop: 2,
    fontSize: 12,
    lineHeight: leading(12, 1.45),
    color: color.ink3,
  },
  error: {
    ...inheritFont,
    marginTop: 4,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.danger,
  },
});

interface StepProps {
  readonly mqtt: HouseholdMqtt;
  readonly form: MqttForm;
  readonly onChange: (form: MqttForm) => void;
}

// Step 1: where the broker is.
export function BrokerStep({
  form,
  onChange,
  onNext,
}: Omit<StepProps, 'mqtt'> & { readonly onNext: () => void }): ReactElement {
  const { t } = useI18n();
  const badPort = !portOK(form.port);
  return (
    <>
      <StepPanel
        eyebrow={t('setupStep', { n: 1, total: STEPS })}
        title={t('mqttWhereBroker')}
        lead={t('mqttWhereBrokerLead')}
      >
        <View style={s.pair}>
          <View style={s.host}>
            <TextRow
              form={form}
              onChange={onChange}
              field="host"
              label={t('mqttHost')}
              placeholder={t('mqttHostExample')}
            />
          </View>
          <View style={s.port}>
            <TextRow
              form={form}
              onChange={onChange}
              field="port"
              label={t('mqttPort')}
              placeholder={String(form.tls ? DEFAULT_TLS_PORT : DEFAULT_PORT)}
            />
          </View>
        </View>
      </StepPanel>
      {badPort && (
        <Hint error followed>
          {t('mqttPortInvalid')}
        </Hint>
      )}
      <Frame>
        <Button wide variant="stockholm" disabled={badPort || !form.host.trim()} onPress={onNext}>
          {t('setupNext')}
        </Button>
      </Frame>
    </>
  );
}

// Step 2: the login, which only some brokers ask for, and TLS. Skip goes on without one.
export function LoginStep({
  mqtt,
  form,
  onChange,
  onNext,
}: StepProps & { readonly onNext: (form: MqttForm) => void }): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <StepPanel
        eyebrow={t('setupStep', { n: 2, total: STEPS })}
        title={t('mqttLogin')}
        lead={t('mqttLoginLead')}
      >
        <TextRow form={form} onChange={onChange} field="username" label={t('mqttUser')} />
        <LabeledField id="mq-password" label={t('mqttPassword')}>
          <PasswordInput
            id="mq-password"
            value={form.password}
            onChange={(password) => onChange({ ...form, password })}
            placeholder={mqtt.hasPassword ? STORED_PASSWORD_MASK : ''}
            autoComplete="new-password"
          />
        </LabeledField>
        {mqtt.hasPassword && !form.password && <Hint>{t('mqttPasswordSet')}</Hint>}
        <View style={s.tls}>
          <SetSwitch
            label={t('mqttTls')}
            desc={t('mqttTlsDesc')}
            on={form.tls}
            onToggle={() => onChange({ ...form, tls: !form.tls })}
          />
        </View>
      </StepPanel>
      <Frame row>
        <Button
          variant="ghost"
          style={s.half}
          onPress={() => onNext({ ...form, username: '', password: '' })}
        >
          {t('mqttSkip')}
        </Button>
        <Button variant="primary" onPress={() => onNext(form)}>
          {t('setupNext')}
        </Button>
      </Frame>
    </>
  );
}

// What the last step found: connected, or not and why.
function Outcome({ phase, form }: { readonly phase: ConnectPhase; readonly form: MqttForm }) {
  const { t } = useI18n();
  if (phase.kind === 'busy')
    return (
      <View role="status" style={s.busy}>
        <Spinner />
        <Text style={s.busyText}>{t('mqttConnecting', { host: form.host.trim() })}</Text>
      </View>
    );
  if (phase.kind === 'done')
    return (
      <View role="status" style={s.outcome}>
        <View aria-hidden style={s.tile}>
          <Icon.check
            width={22}
            height={22}
            strokeWidth={2.2}
            style={{ display: 'block', color: LIVE }}
          />
        </View>
        <View style={s.text}>
          <Text style={s.head}>{t('mqttConnected')}</Text>
          <Text style={s.sub}>{brokerAddress(form)}</Text>
        </View>
      </View>
    );
  const error = phase.kind === 'unsaved' ? t('mqttNotSaved') : phase.error || t('mqttNoAnswer');
  return (
    <View role="alert" style={s.outcome}>
      <View aria-hidden style={s.tile}>
        <Icon.warning width={22} height={22} style={{ display: 'block', color: color.danger }} />
      </View>
      <View style={s.text}>
        <Text style={s.head}>{t('mqttDisconnected')}</Text>
        <Text style={s.error}>{error}</Text>
      </View>
    </View>
  );
}

// Step 3: the settings are saved and the speaker connects; Done once it has, Back and Try
// again when it has not.
export function ConnectStep({
  form,
  phase,
  onBack,
  onRetry,
  onDone,
}: {
  readonly form: MqttForm;
  readonly phase: ConnectPhase;
  readonly onBack: () => void;
  readonly onRetry: () => void;
  readonly onDone: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <StepPanel eyebrow={t('setupStep', { n: 3, total: STEPS })} title={t('mqttConnect')}>
        <Outcome phase={phase} form={form} />
      </StepPanel>
      {phase.kind === 'done' && (
        <Frame>
          <Button wide variant="stockholm" onPress={onDone}>
            {t('mqttDone')}
          </Button>
        </Frame>
      )}
      {(phase.kind === 'failed' || phase.kind === 'unsaved') && (
        <Frame row>
          <Button variant="ghost" style={s.half} onPress={onBack}>
            {t('back')}
          </Button>
          <Button variant="primary" onPress={onRetry}>
            {t('offlineRetry')}
          </Button>
        </Frame>
      )}
    </>
  );
}
