// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement, type ReactNode } from 'react';
import { Linking, Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { Spinner } from '../../atoms/Spinner';
import { ModelArt } from '../../molecules/ModelArt';
import { SegmentedControl } from '../../molecules/SegmentedControl';
import { useI18n } from '../../../lib/i18n';
import type { Room } from '../../../hooks/useRooms';
import { SetupMode } from '../../../native/install/parts';
import type { InstallKey, InstallT } from '../../../native/install/messages';
import { InlineLink } from '../../../ui/InlineLink';
import { Tap } from '../../../ui/Tap';
import { a } from './look';
import type { Found } from './useAddSpeaker';

// Where the owners' install page is: going back to Bose, and the installer for a computer.
export const INSTALL_PAGE = 'https://stein155.github.io/soundtap/owners/install/';
const BACK_TO_BOSE = `${INSTALL_PAGE}#going-back-to-bose`;

type Model = 'st10' | 'st300' | 'wla';

// The speaker's name and model, as Bose's software gave them.
export const named = (p: Found): string => (p.type ? `${p.name} · ${p.type}` : p.name);

// Whether a room is the speaker the search found: by its id, or else by its address.
const isRoom = (room: Room, p: Found): boolean =>
  room.id.toUpperCase() === p.deviceID.toUpperCase() || room.ip === p.ip;

export function Head({
  eyebrow,
  title,
  text,
  note,
  art,
}: {
  readonly eyebrow?: string;
  readonly title: string;
  readonly text?: string;
  // What to know before going on, under the text.
  readonly note?: string | undefined;
  readonly art?: ReactNode;
}): ReactElement {
  const centre = art !== undefined;
  return (
    <View style={[a.head, centre && a.centre]}>
      {art}
      {eyebrow !== undefined && (
        <Text style={[a.eyebrow, centre && a.centred, centre && { marginTop: 14 }]}>{eyebrow}</Text>
      )}
      <Text role="heading" aria-level={1} style={[a.title, centre && a.centred]}>
        {title}
      </Text>
      {text !== undefined && <Text style={[a.text, centre && a.centred]}>{text}</Text>}
      {note !== undefined && <Text style={[a.text, a.know, centre && a.centred]}>{note}</Text>}
    </View>
  );
}

// The page before the search: a speaker, what the page does, and what to do first.
export function Start({
  title,
  text,
}: {
  readonly title: string;
  readonly text: string;
}): ReactElement {
  return (
    <View style={a.start}>
      <View aria-hidden style={[a.art, { width: 120, height: 120, padding: 18 }]}>
        <ModelArt model="SoundTouch 10" />
      </View>
      <Text role="heading" aria-level={1} style={[a.title, a.centred, { marginTop: 20 }]}>
        {title}
      </Text>
      <Text style={[a.text, a.centred, { maxWidth: 320 }]}>{text}</Text>
    </View>
  );
}

export function Row({
  model,
  name,
  sub,
  note,
  children,
}: {
  readonly model: string | undefined;
  readonly name: string;
  readonly sub: string;
  // What to know before a choice, under the model.
  readonly note?: string | undefined;
  readonly children?: ReactNode;
}): ReactElement {
  return (
    <View role="listitem" style={a.row}>
      <View aria-hidden style={a.art}>
        <ModelArt model={model} />
      </View>
      <View style={a.names}>
        <Text style={a.name} numberOfLines={1}>
          {name}
        </Text>
        {sub !== '' && (
          <Text style={a.model} numberOfLines={1}>
            {sub}
          </Text>
        )}
        {note !== undefined && <Text style={a.model}>{note}</Text>}
      </View>
      {children}
    </View>
  );
}

export function Section({ title }: { readonly title: string }): ReactElement {
  return (
    <Text role="heading" aria-level={2} style={a.section}>
      {title}
    </Text>
  );
}

export function Steps({
  lines,
  waiting,
}: {
  readonly lines: string[];
  readonly waiting: string;
}): ReactElement {
  return (
    <>
      <View role="list" style={a.steps}>
        {lines.map((line, i) => (
          <View key={line} role="listitem" style={a.step}>
            <Text style={a.stepNo}>{`${i + 1}.`}</Text>
            <Text style={a.stepText}>{line}</Text>
          </View>
        ))}
      </View>
      <View role="status" style={a.waiting}>
        <Spinner small />
        <Text style={a.waitingText}>{waiting}</Text>
      </View>
    </>
  );
}

// The speakers on the Wi-Fi, by what runs on them: Bose's software, to install, and
// SoundTap, which are in Speakers already. A speaker that answers Bose's API is on Bose's
// software, whatever the household still says about its address: one that just went back
// to Bose may linger there as a SoundTap room for a while. The speaker behind the page is
// listed as any other.
export function FoundList({
  found,
  rooms,
  it,
  onInstall,
}: {
  readonly found: Found[];
  readonly rooms: Room[];
  // The install wizard's own words (native/install/messages).
  readonly it: InstallT;
  readonly onInstall: (p: Found) => void;
}): ReactElement {
  const { t } = useI18n();
  const bose = found.filter((p) => !rooms.some((r) => r.self && isRoom(r, p)));
  const others = rooms.filter((r) => r.self || !found.some((p) => isRoom(r, p)));
  return (
    <>
      {bose.length > 0 && (
        <>
          <Section title={t('addWithBose')} />
          <View role="list">
            {bose.map((p) => (
              <Row
                key={p.deviceID}
                model={p.type}
                name={p.name}
                sub={p.type}
                note={p.untested === true ? it('untestedNote') : undefined}
              >
                <Button small onPress={() => onInstall(p)} label={`${t('addInstall')} · ${p.name}`}>
                  {t('addInstall')}
                </Button>
              </Row>
            ))}
          </View>
        </>
      )}
      {others.length > 0 && (
        <>
          <Section title={t('addWithSoundTap')} />
          <View role="list">
            {others.map((r) => (
              <Row key={r.id} model={r.model} name={r.name} sub={r.model} />
            ))}
          </View>
          <Text style={a.note}>{t('addInSpeakersNote')}</Text>
        </>
      )}
    </>
  );
}

export function Confirm({
  speaker,
  t,
}: {
  readonly speaker: Found;
  readonly t: InstallT;
}): ReactElement {
  return (
    <>
      <Head
        art={
          <View aria-hidden style={[a.art, { width: 148, height: 148, padding: 22 }]}>
            <ModelArt model={speaker.type} />
          </View>
        }
        eyebrow={named(speaker)}
        title={t('confirmTitle')}
        text={t('confirmText')}
        note={speaker.untested === true ? t('untestedNote') : undefined}
      />
      <Section title={t('confirmChanges')} />
      <View style={a.list}>
        <Text style={a.item}>{`• ${t('confirmOverwrite')}`}</Text>
        <Text style={a.item}>{`• ${t('confirmControl')}`}</Text>
        <Text style={a.item}>
          {`• ${t('confirmBack')} `}
          <InlineLink href={BACK_TO_BOSE}>{t('confirmBackLink')}</InlineLink>
        </Text>
      </View>
    </>
  );
}

// Setup mode, per model: the ST10 and ST20 by their keys, the ST300 by itself when it
// finds no Wi-Fi it knows, the Wireless Link by its two buttons.
export function SetupSteps({ t }: { readonly t: InstallT }): ReactElement {
  const { t: tt } = useI18n();
  const [model, setModel] = useState<Model>('st10');
  const first: Record<Model, string[]> = {
    st10: [tt('addSetupHold'), tt('addSetupLight')],
    st300: [tt('addSetupSt300')],
    wla: [tt('addSetupLink')],
  };
  return (
    <>
      <Head title={tt('addSetupTitle')} text={tt('addSetupText')} />
      <View style={a.tabs}>
        <SegmentedControl
          label={tt('addSetupTitle')}
          value={model}
          onChange={setModel}
          options={[
            { value: 'st10', label: 'SoundTouch 10 / 20' },
            { value: 'st300', label: 'SoundTouch 300' },
            { value: 'wla', label: 'Wireless Link' },
          ]}
        />
      </View>
      {model === 'st10' && (
        <SetupMode
          model="st10"
          labels={{
            preset: t('apKeyPreset'),
            volume: t('apKeyVolume'),
            // SoundTap's own setup mode: its light stays on, where Bose's blinks.
            light: tt('addSetupSee'),
            display: t('apSeeDisplay'),
          }}
        />
      )}
      <Steps
        lines={[...first[model], tt('addSetupJoin'), tt('addSetupBack')]}
        waiting={tt('addSetupWaiting')}
      />
    </>
  );
}

export function Failed({
  speaker,
  clock,
  why,
  it,
  onApp,
}: {
  readonly speaker: Found;
  readonly clock: boolean;
  // Why the speaker could not start the install, when it said.
  readonly why?: InstallKey | undefined;
  // The install wizard's own words (native/install/messages).
  readonly it: InstallT;
  // The app's own install through setup mode; a web page has none.
  readonly onApp?: (() => void) | undefined;
}): ReactElement {
  const { t } = useI18n();
  const way = (title: string, text: string, onPress: () => void) => (
    <Tap label={title} onPress={onPress} style={a.row}>
      <View style={a.names}>
        <Text style={a.name}>{title}</Text>
        <Text style={a.model}>{text}</Text>
      </View>
    </Tap>
  );
  return (
    <>
      <Head
        eyebrow={named(speaker)}
        title={it('failedTitle')}
        text={t(clock ? 'addFailedClock' : 'addFailedOther', { name: speaker.name })}
      />
      {why !== undefined && <Text style={a.note}>{it(why)}</Text>}
      <Section title={t('addOtherWays')} />
      {onApp && way(t('addWithApp'), t('addWithAppText'), onApp)}
      {way(t('addWithComputer'), t('addWithComputerText'), () => {
        Linking.openURL(INSTALL_PAGE).catch(() => undefined);
      })}
    </>
  );
}
