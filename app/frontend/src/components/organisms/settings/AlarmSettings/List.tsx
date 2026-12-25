// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { SubPage } from '../../../molecules/Accordion';
import { Frame } from '../../../molecules/SaveBar';
import { row } from '../../../molecules/SetItem/styles';
import { SetMenu } from '../../../molecules/SetMenu';
import type { Alarms } from '../../../../hooks/useAlarms';
import { alarmPlays, clockOf, daysText } from '../../../../lib/alarms';
import { useI18n } from '../../../../lib/i18n';
import type { Preset, WakeAlarm } from '../../../../lib/types';
import { Tap } from '../../../../ui/Tap';
import { a } from './look';
import { useRun } from '../../../../hooks/useRun';

interface RowProps {
  readonly alarm: WakeAlarm;
  readonly plays: string;
  // The speaker has no time yet: an alarm that is on says that it will not ring.
  readonly noTime: boolean;
  readonly onToggle: () => void;
  // Opens it; a speaker with a single alarm of old only switches it.
  readonly onOpen: (() => void) | undefined;
}

// One alarm: its time, what it is for, when it goes off and what it plays, and its switch.
function AlarmRow({ alarm, plays, noTime, onToggle, onOpen }: RowProps): ReactElement {
  const { t, lang } = useI18n();
  const off = !alarm.enabled && a.off;
  const time = clockOf(alarm.time);
  const text = (
    <>
      <Text style={[a.time, off]}>{time}</Text>
      {Boolean(alarm.name) && <Text style={[a.name, off]}>{alarm.name}</Text>}
      <Text style={[a.line, !alarm.name && a.unnamed, off]}>
        {`${daysText(alarm.days, lang, t)} · ${plays}`}
      </Text>
      {noTime && alarm.enabled && <Text style={[a.line, a.wait]}>{t('alarmNoTimeShort')}</Text>}
    </>
  );
  return (
    <View style={a.row}>
      {onOpen ? (
        <Tap onPress={onOpen} style={a.open} hoveredStyle={a.hovered}>
          {text}
        </Tap>
      ) : (
        <View style={a.open}>{text}</View>
      )}
      <Tap
        role="switch"
        label={`${t('page_alarm')} ${time}`}
        checked={alarm.enabled}
        onPress={onToggle}
        style={a.switch}
      >
        <View aria-hidden style={[row.switch, alarm.enabled && row.switchOn]}>
          <View style={[row.knob, alarm.enabled && row.knobOn]} />
        </View>
      </Tap>
    </View>
  );
}

// The speaker's alarms, earliest first, and the way to a new one.
export function AlarmList({
  name,
  presets,
  alarms: { list, many, change },
  noTime,
  onAdd,
  onOpen,
  onBack,
}: {
  readonly name: string;
  readonly presets: readonly (Preset | null)[];
  readonly alarms: Alarms;
  readonly noTime: boolean;
  readonly onAdd: () => void;
  readonly onOpen: (alarm: WakeAlarm) => void;
  readonly onBack: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { error, run } = useRun();
  const add = { icon: 'plus', label: t('alarmAdd'), onPress: onAdd } as const;
  return (
    <SubPage open onBack={onBack} title={t('alarms')} action={many ? add : undefined}>
      <SetMenu title={name} note={many ? t('alarmIntro') : t('alarmNeedsUpdate')}>
        {list.map((alarm) => (
          <AlarmRow
            key={alarm.id}
            alarm={alarm}
            plays={alarmPlays(alarm, presets, t)}
            noTime={noTime}
            onToggle={() => run(async () => change({ ...alarm, enabled: !alarm.enabled }))}
            onOpen={many ? () => onOpen(alarm) : undefined}
          />
        ))}
      </SetMenu>
      {noTime && (
        <Hint error role="alert">
          {t('alarmNoTime')}
        </Hint>
      )}
      {error !== '' && (
        <Hint error role="alert">
          {error}
        </Hint>
      )}
      {many && (
        <Frame>
          <Button wide variant="stockholm" onPress={onAdd}>
            {t('alarmAdd')}
          </Button>
        </Frame>
      )}
    </SubPage>
  );
}
