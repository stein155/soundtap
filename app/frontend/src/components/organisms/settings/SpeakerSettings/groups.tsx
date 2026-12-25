// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, type ReactElement, type ReactNode } from 'react';
import { Accordion, SubPage, type useAccordionGroup } from '../../../molecules/Accordion';
import { SetItem, SetSwitch } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { Hero } from './Hero';
import { NameRow } from './NameRow';
import { Alarms } from '../AlarmSettings/loadAlarms';
import { DisplaySettings } from '../DisplaySettings';
import { BluetoothSettings } from '../BluetoothSettings';
import { StereoPair } from '../StereoPair';
import { SoundSettings, hasSound } from '../SoundSettings';
import { MaxVolumeRow } from './MaxVolumeRow';
import { NetworkSettings } from '../NetworkSettings';
import { UpdateSettings } from '../UpdateSettings';
import { SupportSettings } from '../SystemSettings';
import { DeveloperSettings } from '../DeveloperSettings';
import type { useSpeakerSettings, SpeakerForm } from '../../../../hooks/useSpeakerSettings';
import { useUpdateAvailable } from '../../../../hooks/useUpdateAvailable';
import { useI18n } from '../../../../lib/i18n';
import type { BassCaps, NetworkInfo, Settings, Soundbar } from '../../../../lib/types';
import { versionLabel } from '../../../../lib/version';
import { alarmsOf, alarmsSummary, noTime } from '../../../../lib/alarms';
import { bluetoothSummary, hasBass, networkSummary } from '../../../../lib/summaries';
import { formatBass } from '../../../../lib/format';
import { speakerArg, type Room } from '../../../../hooks/useRooms';

export type Section =
  | 'name'
  | 'sound'
  | 'maxVolume'
  | 'alarm'
  | 'display'
  | 'bluetooth'
  | 'stereo'
  | 'wifi'
  | 'updates'
  | 'support'
  | 'developer';

export type Page = ReturnType<typeof useSpeakerSettings>;
export type Open = ReturnType<typeof useAccordionGroup<Section>>;
export type Commit = <K extends keyof SpeakerForm>(field: K, value: SpeakerForm[K]) => void;

// The speaker at the top, as on its card: its drawing, name, model and version. Its row
// opens the page to rename it, with its own Save.
export function SpeakerHeader({
  page,
  name,
  model,
  open,
  saveBar,
}: {
  readonly page: Page;
  readonly name: string;
  readonly model: string;
  readonly open: ReturnType<Open>;
  readonly saveBar: ReactNode;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <Hero
        label={`${t('name')}: ${name}`}
        name={name}
        lines={[model, versionLabel(page.version)]}
        model={model}
        onPress={open.onToggle}
      />
      <SubPage open={open.open} onBack={open.onToggle} title={t('name')}>
        <NameRow
          label={t('name')}
          value={page.form?.name ?? ''}
          placeholder={t('namePlaceholder')}
          onChange={(v) => page.set('name', v)}
        />
        {saveBar}
      </SubPage>
    </>
  );
}

// What the Sound page shows and how its bass goes to the speaker.
export interface Sound {
  caps: BassCaps;
  soundbar: Soundbar | null | undefined;
  mono: boolean;
  onBass: (bass: number) => void;
  // The speaker's name, for what a failure there says.
  name: string;
}

// The Sound row: its page, on every speaker that has anything to set there, with the
// bass beside it where that is all it has.
function SoundRow({
  sound,
  bass,
  speaker,
  open,
}: {
  readonly sound: Sound;
  readonly bass: number;
  readonly speaker: string | undefined;
  readonly open: ReturnType<Open>;
}): ReactElement | null {
  const { t } = useI18n();
  if (!hasSound(sound.caps, sound.soundbar, sound.mono)) return null;
  const summary =
    sound.soundbar === undefined && hasBass(sound.caps)
      ? `${t('bass')} ${formatBass(bass)}`
      : undefined;
  return (
    <Accordion {...open} icon="volume" title={t('sound')} summary={summary}>
      <SoundSettings
        bass={bass}
        caps={sound.caps}
        soundbar={sound.soundbar}
        speaker={speaker}
        name={sound.name}
        mono={sound.mono}
        onBass={sound.onBass}
      />
    </Accordion>
  );
}

// The Alarms row, and the pages behind it. They load when first opened; each alarm is saved on
// its own.
function AlarmsRow({
  page,
  settings,
  name,
  speaker,
  open: { open, onToggle },
}: {
  readonly page: Page;
  readonly settings: Settings;
  readonly name: string;
  readonly speaker: string;
  readonly open: ReturnType<Open>;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <SetItem
        icon="alarm"
        label={t('alarms')}
        meta={alarmsSummary(alarmsOf(settings).list, t, noTime(settings))}
        onPress={onToggle}
      />
      {open && (
        <Suspense
          fallback={
            <SubPage open onBack={onToggle} title={t('alarms')}>
              <SettingsLoading groups={[2]} />
            </SubPage>
          }
        >
          <Alarms
            speaker={speaker}
            name={name}
            settings={settings}
            presets={page.presets}
            onBack={onToggle}
          />
        </Suspense>
      )}
    </>
  );
}

// The Speaker group: its Sound page, idle standby, the alarms, the ST20's clock, Bluetooth and the stereo pair.
export function SpeakerGroup({
  page,
  settings,
  form,
  saved,
  room,
  rooms,
  section,
  commit,
  onRenamed,
  sound,
}: {
  readonly page: Page;
  readonly settings: Settings;
  readonly form: SpeakerForm;
  readonly saved: SpeakerForm;
  readonly room: Room;
  readonly rooms: Room[];
  readonly section: Open;
  readonly commit: Commit;
  readonly onRenamed: () => void;
  readonly sound: Sound;
}): ReactElement {
  const { t } = useI18n();
  const speaker = speakerArg(room);
  const { display } = form;
  return (
    <SetMenu title={t('speaker')}>
      <SoundRow sound={sound} bass={form.bass} speaker={speaker} open={section('sound')} />
      <SetSwitch
        icon="power"
        label={t('autoOff')}
        desc={t('autoOffHint')}
        on={form.autoOff >= 0}
        onToggle={() => commit('autoOff', form.autoOff >= 0 ? -1 : 0)}
      />
      {settings.maxVolume !== undefined && (
        <MaxVolumeRow page={page} commit={commit} open={section('maxVolume')} />
      )}
      <AlarmsRow
        page={page}
        settings={settings}
        name={saved.name || room.name}
        speaker={speaker}
        open={section('alarm')}
      />
      {display && (
        <Accordion
          {...section('display')}
          icon="display"
          title={t('page_display')}
          summary={display.clockOff ? t('off') : t('stateOn')}
        >
          <DisplaySettings
            config={display}
            onChange={(patch) => commit('display', { ...display, ...patch })}
          />
        </Accordion>
      )}
      {page.bluetooth?.adapter === true && (
        <Accordion
          {...section('bluetooth')}
          icon="bluetooth"
          title={t('page_bluetooth')}
          summary={bluetoothSummary(page.bluetooth, t)}
        >
          <BluetoothSettings speaker={speaker} initial={page.bluetooth} />
        </Accordion>
      )}
      {/* With no other speaker there is no pair to make, but half of one may be left. */}
      {(rooms.length > 1 || section('stereo').open) && (
        <Accordion {...section('stereo')} icon="stereo" title={t('stereoPair')}>
          <StereoPair room={room} rooms={rooms} onChanged={onRenamed} />
        </Accordion>
      )}
    </SetMenu>
  );
}

// Connection and Maintenance: Wi-Fi, then updates, help and what only developers need.
export function SystemGroups({
  page,
  room,
  network,
  section,
  crashReports,
  onCrashReports,
}: {
  readonly page: Page;
  readonly room: Room;
  readonly network: NetworkInfo | null;
  readonly section: Open;
  readonly crashReports: boolean;
  readonly onCrashReports: (on: boolean) => void;
}): ReactElement {
  const { t } = useI18n();
  const speaker = speakerArg(room);
  const newer = useUpdateAvailable(speaker, page.version);
  return (
    <SetMenu title={t('connectionMaintenance')}>
      <Accordion
        {...section('wifi')}
        icon="wifi"
        title={t('wifiLabel')}
        summary={networkSummary(network, t)}
      >
        <NetworkSettings network={network} speaker={speaker} speakerName={room.name} />
      </Accordion>
      <Accordion
        {...section('updates')}
        icon="refresh"
        title={t('page_updates')}
        // Neither the version nor the badge while it is not known which of the two it is.
        summary={newer === false ? versionLabel(page.version) : undefined}
        badge={newer === true ? t('updatesNewBadge') : undefined}
      >
        <UpdateSettings speaker={speaker} version={page.version} />
      </Accordion>
      <Accordion {...section('support')} icon="help" title={t('helpSupport')}>
        <SupportSettings speaker={speaker} onOpen={(to) => section(to).onToggle()} />
      </Accordion>
      <Accordion {...section('developer')} icon="code" title={t('forDevelopers')}>
        <DeveloperSettings
          speaker={speaker}
          crashReports={crashReports}
          onCrashReports={onCrashReports}
        />
      </Accordion>
    </SetMenu>
  );
}
