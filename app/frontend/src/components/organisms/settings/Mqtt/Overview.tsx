// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Icon } from '../../../atoms/Icon';
import { Frame } from '../../../molecules/SaveBar';
import { SetItem } from '../../../molecules/SetItem';
import { row } from '../../../molecules/SetItem/styles';
import { SetMenu } from '../../../molecules/SetMenu';
import {
  DEFAULT_DISCOVERY_PREFIX,
  type HouseholdMqtt,
  type MqttForm,
} from '../../../../hooks/useHouseholdMqtt';
import { useI18n } from '../../../../lib/i18n';
import { paragraph } from '../../../../ui/roles';
import { Tap } from '../../../../ui/Tap';
import { asDiv, color, inheritFont, leading, radius, weight } from '../../../../ui/tokens';
import { Dot, LIVE, Tile } from '../BluetoothSettings/parts';
import { StepPanel, TextRow, brokerAddress } from './parts';

const s = StyleSheet.create({
  intro: { ...asDiv, alignItems: 'center', paddingVertical: 24, paddingHorizontal: 16 },
  titleLine: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 8, marginTop: 14 },
  title: { ...inheritFont, fontSize: 17, ...weight(700), color: color.ink },
  badge: {
    ...inheritFont,
    paddingVertical: 3,
    paddingHorizontal: 7,
    borderRadius: radius,
    backgroundColor: color.surface2,
    boxShadow: `inset 0 0 0 1px ${color.borderStrong}`,
    fontSize: 10,
    ...weight(700),
    letterSpacing: 0.5,
    textTransform: 'uppercase',
    color: color.ink2,
  },
  desc: {
    ...inheritFont,
    maxWidth: 260,
    marginTop: 4,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    textAlign: 'center',
    color: color.ink3,
  },
  brokerText: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  label: { ...inheritFont, fontSize: 15, color: color.ink },
  link: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 6, marginTop: 2 },
  linkText: { ...inheritFont, fontSize: 12, color: color.ink2 },
  address: { ...inheritFont, flexShrink: 0, fontSize: 13, color: color.ink3 },
});

// MQTT is off: what it is for, and Set up at the bottom.
export function OffView({ onSetUp }: { readonly onSetUp: () => void }): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <SetMenu>
        <View style={s.intro}>
          <Tile icon="mqtt" size={56} />
          <View style={s.titleLine}>
            <Text role="heading" aria-level={2} style={s.title}>
              {t('page_mqtt')}
            </Text>
            <Text style={s.badge}>{t('off')}</Text>
          </View>
          <Text {...paragraph} style={s.desc}>
            {t('mqttIntro')}
          </Text>
        </View>
      </SetMenu>
      <Frame>
        <Button wide variant="stockholm" onPress={onSetUp}>
          {t('mqttSetUp')}
        </Button>
      </Frame>
    </>
  );
}

// Whether the speakers are linked to the broker: every online one, as they report it.
// Nothing until their first answers are in.
function linkState(mqtt: HouseholdMqtt): boolean | null {
  if (mqtt.online.every((r) => mqtt.links[r.id] === undefined)) return null;
  return mqtt.online.every((r) => mqtt.links[r.id]?.connected === true);
}

// The broker row: where it is, and whether the speakers are connected to it.
function BrokerRow({
  mqtt,
  form,
  onPress,
}: {
  readonly mqtt: HouseholdMqtt;
  readonly form: MqttForm;
  readonly onPress: () => void;
}): ReactElement {
  const { t } = useI18n();
  const linked = linkState(mqtt);
  return (
    <Tap onPress={onPress} style={[row.row, { minHeight: 60 }]} hoveredStyle={row.hovered}>
      <View style={s.brokerText}>
        <Text style={s.label}>{t('mqttBroker')}</Text>
        {linked !== null && (
          <View style={s.link}>
            {linked && <Dot colour={LIVE} />}
            <Text style={s.linkText}>{linked ? t('mqttLinkUp') : t('mqttDisconnected')}</Text>
          </View>
        )}
      </View>
      <Text style={s.address}>{brokerAddress(form)}</Text>
      <View aria-hidden style={row.chevron}>
        <Icon.chevron
          width={18}
          height={18}
          strokeWidth={2}
          style={{ display: 'block', color: color.ink3 }}
        />
      </View>
    </Tap>
  );
}

// MQTT is on: the broker, the login and the advanced settings, each opening its own
// page, and Turn off at the bottom.
export function OnView({
  mqtt,
  form,
  onBroker,
  onLogin,
  onAdvanced,
}: {
  readonly mqtt: HouseholdMqtt;
  readonly form: MqttForm;
  readonly onBroker: () => void;
  readonly onLogin: () => void;
  readonly onAdvanced: () => void;
}): ReactElement {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const turnOff = async () => {
    setBusy(true);
    try {
      await mqtt.save({ ...form, password: '', enabled: false });
    } catch {
      // The speakers that did not take it are named below (failedOn).
    }
    setBusy(false);
  };
  return (
    <>
      <SetMenu>
        <BrokerRow mqtt={mqtt} form={form} onPress={onBroker} />
        <SetItem
          label={t('mqttLogin')}
          meta={form.username || t('mqttNoLogin')}
          onPress={onLogin}
        />
        <SetItem
          label={t('mqttAdvanced')}
          desc={t('mqttDiscoveryPrefix')}
          plain
          onPress={onAdvanced}
        />
      </SetMenu>
      {mqtt.failedOn.length > 0 && (
        <Hint error followed>{`${t('saveFailedOn')} ${mqtt.failedOn.join(', ')}`}</Hint>
      )}
      <Frame>
        <Button
          wide
          variant="ghost"
          disabled={busy}
          busy={busy}
          onPress={() => {
            void turnOff();
          }}
        >
          {t('mqttTurnOff')}
        </Button>
      </Frame>
    </>
  );
}

// The advanced page: the discovery prefix. Each speaker publishes under a base topic of its
// own (one shared topic would collide), so there is no topic prefix for all of them to set
// here.
export function AdvancedPage({
  mqtt,
  form,
  onSaved,
}: {
  readonly mqtt: HouseholdMqtt;
  readonly form: MqttForm;
  readonly onSaved: () => void;
}): ReactElement {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      await mqtt.save();
      onSaved();
    } catch {
      setBusy(false);
    }
  };
  return (
    <>
      <StepPanel title={t('mqttAdvanced')} lead={t('mqttAdvancedLead')}>
        <TextRow
          form={form}
          onChange={mqtt.setForm}
          field="discoveryPrefix"
          label={t('mqttDiscoveryPrefix')}
          placeholder={DEFAULT_DISCOVERY_PREFIX}
        />
        <Hint>{t('mqttDiscoveryDesc')}</Hint>
      </StepPanel>
      {mqtt.failedOn.length > 0 && (
        <Hint error followed>{`${t('saveFailedOn')} ${mqtt.failedOn.join(', ')}`}</Hint>
      )}
      <Frame>
        <Button
          wide
          variant="stockholm"
          disabled={!mqtt.dirty || busy}
          busy={busy}
          onPress={() => {
            void save();
          }}
        >
          {t('save')}
        </Button>
      </Frame>
    </>
  );
}
