// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Icon } from '../../../atoms/Icon';
import { SubPage } from '../../../molecules/Accordion';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { StatusCard } from '../../../molecules/StatusCard';
import { useReportDirty } from '../../../../hooks/useReportDirty';
import {
  useHouseholdMqtt,
  type HouseholdMqtt,
  type MqttForm,
} from '../../../../hooks/useHouseholdMqtt';
import { useI18n } from '../../../../lib/i18n';
import type { Room } from '../../../../hooks/useRooms';
import { AdvancedPage, OffView, OnView } from './Overview';
import { useConnect } from './useConnect';
import { BrokerStep, ConnectStep, LoginStep } from './Wizard';

type Step = 1 | 2 | 3;

// What is open over the MQTT page: the set-up at one of its steps (entered at `entry`: the
// broker row starts at the broker, the login row at the login), or the advanced page.
type Open = { page: 'setup'; step: Step; entry: Step } | { page: 'advanced' } | null;

// The set-up, a page of its own in three steps: the broker, the login, then save and see
// whether the speakers connect. Back goes a step back, and out at the step it came in at.
function SetUp({
  mqtt,
  form,
  step,
  entry,
  onStep,
  onClose,
}: {
  readonly mqtt: HouseholdMqtt;
  readonly form: MqttForm;
  readonly step: Step;
  readonly entry: Step;
  readonly onStep: (step: Step) => void;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { phase, connect } = useConnect(mqtt);
  const back = () => (step > entry ? onStep(step === 3 ? 2 : 1) : onClose());
  const go = (next: MqttForm) => {
    onStep(3);
    void connect(next);
  };
  return (
    <SubPage open onBack={back} title={t('mqttSetUpTitle')}>
      {step === 1 && <BrokerStep form={form} onChange={mqtt.setForm} onNext={() => onStep(2)} />}
      {step === 2 && <LoginStep mqtt={mqtt} form={form} onChange={mqtt.setForm} onNext={go} />}
      {step === 3 && (
        <ConnectStep
          form={form}
          phase={phase}
          onBack={() => onStep(2)}
          onRetry={() => go(form)}
          onDone={onClose}
        />
      )}
    </SubPage>
  );
}

// MQTT for the whole household (useHouseholdMqtt), for hubs such as Node-RED and openHAB.
// Off, the page says what it is for and offers the set-up; on, it shows the broker and
// whether the speakers reach it, and turns it off.
export function Mqtt({
  rooms,
  onDirty,
}: {
  readonly rooms: Room[];
  readonly onDirty?: (dirty: boolean) => void;
}): ReactElement {
  const { t } = useI18n();
  const mqtt = useHouseholdMqtt(rooms);
  const [open, setOpen] = useState<Open>(null);
  useReportDirty(mqtt.dirty, onDirty);
  const { form, stored } = mqtt;
  if (mqtt.loading) return <SettingsLoading groups={[3]} titled={false} />;
  if (mqtt.loadFailed || !form)
    return <StatusCard icon={<Icon.globe width="22" height="22" />}>{t('offline')}</StatusCard>;

  // Leaving a page without finishing it drops what was typed there.
  const close = () => {
    mqtt.setForm(stored);
    setOpen(null);
  };
  if (open?.page === 'setup')
    return (
      <SetUp
        mqtt={mqtt}
        form={form}
        step={open.step}
        entry={open.entry}
        onStep={(step) => setOpen({ ...open, step })}
        onClose={close}
      />
    );
  if (open?.page === 'advanced')
    return (
      <SubPage open onBack={close} title={t('mqttAdvanced')}>
        <AdvancedPage mqtt={mqtt} form={form} onSaved={() => setOpen(null)} />
      </SubPage>
    );
  const setUp = (entry: Step) => setOpen({ page: 'setup', step: entry, entry });
  if (stored?.enabled !== true) return <OffView onSetUp={() => setUp(1)} />;
  return (
    <OnView
      mqtt={mqtt}
      form={form}
      onBroker={() => setUp(1)}
      onLogin={() => setUp(2)}
      onAdvanced={() => setOpen({ page: 'advanced' })}
    />
  );
}
