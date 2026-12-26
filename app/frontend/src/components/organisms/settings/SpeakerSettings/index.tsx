// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useRef, useState, type ReactElement } from 'react';
import { useReportDirty } from '../../../../hooks/useReportDirty';
import { failureText } from '../../../../lib/failure';
import { Hint } from '../../../atoms/Hint';
import { useAccordionGroup } from '../../../molecules/Accordion';
import { SaveBar } from '../../../molecules/SaveBar';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { FactoryReset } from '../SystemSettings';
import { CrashNotice } from '../CrashReport';
import { SelfTestNotice } from '../SelfTest';
import { TrialCard } from '../../TrialSheet/notice';
import { useTrial } from '../../../../hooks/trials';
import { useSpeakerSettings } from '../../../../hooks/useSpeakerSettings';
import { useI18n } from '../../../../lib/i18n';
import { useNotify } from '../../../../hooks/useNotify';
import type { BassCaps } from '../../../../lib/types';
import { speakerArg, type Room } from '../../../../hooks/useRooms';
import {
  SpeakerGroup,
  SpeakerHeader,
  SystemGroups,
  type Commit,
  type Page,
  type Section,
} from './groups';
import { OfflineSpeaker } from './Offline';

// What a speaker reports when it cannot say what its bass can do.
const UNKNOWN_BASS = { actual: 0, target: 0, min: -9, max: 0, default: 0 };
const bassCapsOf = (s: { bass?: BassCaps }): BassCaps => s.bass ?? UNKNOWN_BASS;

// How long the bass slider rests before its value goes to the speaker.
const BASS_SEND_MS = 400;

interface Props {
  readonly room: Room;
  readonly rooms: Room[];
  readonly onRenamed: () => void;
  readonly onDirty?: (dirty: boolean) => void;
  // Called once it has something to show: the settings, or that the speaker is away.
  readonly onReady?: () => void;
  // Opens at this page of its own instead of its list.
  readonly section?: Section | null;
}

// What the page's controls do: a switch or choice goes to the speaker at once, the bass
// once the slider rests, and the name on its Save. error is the
// last refusal.
function useSpeakerActions(page: Page, onRenamed: () => void) {
  const { t } = useI18n();
  const [error, setError] = useState('');
  const bassTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(bassTimer.current), []);
  const notify = useNotify();
  const fail = (e: unknown) => setError(failureText(e, t('saveFailed'), t));
  const commit: Commit = (field, value) => {
    setError('');
    page.commit(field, value).catch((e: unknown) => {
      // In the page's toast: the control may be on a row's own page (Maximum volume, Sound),
      // which hides the list this page's own line is on.
      if (notify) notify(failureText(e, t('saveFailed'), t));
      else fail(e);
    });
  };
  const onBass = (bass: number) => {
    page.set('bass', bass);
    window.clearTimeout(bassTimer.current);
    bassTimer.current = window.setTimeout(() => commit('bass', bass), BASS_SEND_MS);
  };
  const save = async () => {
    setError('');
    try {
      if (await page.save()) onRenamed();
    } catch (e) {
      fail(e);
      throw e;
    }
  };
  const saveBar = (
    <>
      {error !== '' && (
        <Hint error followed>
          {error}
        </Hint>
      )}
      <SaveBar dirty={page.dirty} onSave={save} />
    </>
  );
  return { error, commit, onBass, saveBar };
}

// A model SoundTap was not tested on, or one it only runs on as a preview.
function ModelNotes({
  untested,
  preview,
}: {
  readonly untested: boolean;
  readonly preview: boolean;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      {untested && (
        <Hint role="status" followed>
          {t('untestedModel')}
        </Hint>
      )}
      {preview && (
        <Hint error role="status" followed>
          {t('previewModel')}
        </Hint>
      )}
    </>
  );
}

// One speaker's settings, laid out as Stockholm's Speaker Details in groups: the speaker
// itself (its name opens a page to change it), Speaker (Sound first), Connection and Maintenance,
// with the factory reset apart at the bottom. A switch, slider or choice goes to the
// speaker at once; the name, which is typed, has its own Save, and so has each alarm.
export function SpeakerSettings({
  room,
  rooms,
  onRenamed,
  onDirty,
  onReady,
  section: at,
}: Props): ReactElement {
  const speaker = speakerArg(room);
  const page = useSpeakerSettings(speaker, room.name);
  const section = useAccordionGroup<Section>(at);
  const { settings, form, saved } = page;
  useReportDirty(page.dirty, onDirty);
  // Switched on the developer page; the notice above the name follows at once.
  const [crashOn, setCrashOn] = useState<boolean | null>(null);
  const { error, commit, onBass, saveBar } = useSpeakerActions(page, onRenamed);
  // One question at a time: whether SoundTap works at all goes before a crash to report.
  const trial = useTrial(speaker) !== null;

  const loaded = settings === null || !!(settings && form && saved);
  const ready = useEffectEvent(() => onReady?.());
  useEffect(() => {
    if (loaded) ready();
  }, [loaded]);

  if (settings === null)
    return <OfflineSpeaker name={room.name} model={room.model} onRetry={page.retry} />;
  // The form follows the first answer a render later: until then the page still loads,
  // where it said for one frame that the speaker did not answer.
  if (!settings || !form || !saved) return <SettingsLoading hero groups={[4, 4]} />;

  const model = settings.model || room.model;
  return (
    <>
      <TrialCard speaker={speaker} />
      <SelfTestNotice speaker={speaker} />
      <CrashNotice speaker={speaker} enabled={!trial && (crashOn ?? settings.crashReports)} />
      <ModelNotes untested={settings.untested === true} preview={settings.preview === true} />
      {error !== '' && (
        <Hint error role="alert" followed>
          {error}
        </Hint>
      )}
      <SpeakerHeader
        page={page}
        name={saved.name || room.name}
        model={model}
        open={section('name')}
        saveBar={saveBar}
      />
      <SpeakerGroup
        page={page}
        settings={settings}
        form={form}
        saved={saved}
        room={room}
        rooms={rooms}
        section={section}
        commit={commit}
        onRenamed={onRenamed}
        sound={{
          caps: bassCapsOf(settings),
          soundbar: settings.soundbar,
          mono: model === 'SoundTouch 10',
          onBass,
          name: room.name,
        }}
      />
      <SystemGroups
        page={page}
        room={room}
        network={settings.network ?? null}
        section={section}
        crashReports={crashOn ?? settings.crashReports}
        onCrashReports={setCrashOn}
      />
      <FactoryReset speaker={speaker} />
    </>
  );
}
