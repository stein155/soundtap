// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button, ButtonLink } from '../../../atoms/Button';
import { Checkbox } from '../../../atoms/Checkbox';
import { Hint } from '../../../atoms/Hint';
import { Icon } from '../../../atoms/Icon';
import { TextButton } from '../../../atoms/TextButton';
import { SubPage } from '../../../molecules/Accordion';
import { Frame } from '../../../molecules/SaveBar';
import { LabeledField } from '../../../molecules/LabeledField';
import { PasswordInput } from '../../../molecules/PasswordInput';
import { SetMenu } from '../../../molecules/SetMenu';
import type { HouseholdSpotify } from '../../../../hooks/useHouseholdSpotify';
import type { Room } from '../../../../hooks/useRooms';
import { keyLooksRight } from '../../../../lib/api';
import { useI18n } from '../../../../lib/i18n';
import { listed } from '../../../../lib/scenes';
import { Tap } from '../../../../ui/Tap';
import { asDiv, color, gutter, inheritFont, leading, weight } from '../../../../ui/tokens';
import { LIVE } from '../BluetoothSettings/parts';
import { StepPanel } from '../Mqtt/parts';
import { sp } from '../../SpeakersSheet/look';
import { Disc } from '../../SpeakersSheet/parts';
import { DASHBOARD, HowTo, SPOTIFY_APP, SpeakerRow, arrived, said } from './parts';

export type Step = 'key' | 'paste' | 'speakers' | 'install' | 'pair' | 'done' | 'badKey';

const s = StyleSheet.create({
  half: { flexGrow: 1, flexShrink: 1, flexBasis: '0%' },
  field: { ...asDiv, paddingVertical: 16, paddingHorizontal: gutter },
  lost: { ...asDiv, alignItems: 'center', marginTop: 14 },
  pick: { paddingHorizontal: gutter },
  line: { ...inheritFont, fontSize: 13, color: color.ink3 },
  done: { ...asDiv, alignItems: 'center', paddingVertical: 28, paddingHorizontal: gutter, gap: 10 },
  doneTitle: {
    ...inheritFont,
    fontSize: 22,
    ...weight(600),
    color: color.ink,
    textAlign: 'center',
  },
  doneLead: {
    ...inheritFont,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink3,
    textAlign: 'center',
  },
});

// The speaker's own line in the list of speakers to pick: this one, its model, or silent.
function pickLine(room: Room, answered: boolean, t: ReturnType<typeof useI18n>['t']): string {
  if (!room.online || !answered) return t('offline');
  return room.self ? t('soloistThisSpeaker') : room.model;
}

// The set-up: make a key, paste it, pick the speakers, install, and choose each speaker once
// in the Spotify app. With one speaker to pick from, the picking is left out.
export function Wizard({
  hh,
  candidates,
  start,
  onClose,
}: {
  readonly hh: HouseholdSpotify;
  // The speakers the set-up is for: all of them, those without Spotify yet (Add), or those
  // with it (Replace key), in the household's order.
  readonly candidates: Room[];
  readonly start: Step;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  const [step, setStep] = useState<Step>(start);
  const [key, setKey] = useState('');
  const can = candidates.filter(
    (r) => r.online && hh.setups[r.id] !== undefined && hh.setups[r.id] !== null
  );
  const [picked, setPicked] = useState<ReadonlySet<string>>(() => new Set(can.map((r) => r.id)));
  // The speakers the key went to, and those it did not reach.
  const [targets, setTargets] = useState<Room[]>(start === 'pair' ? can : []);
  const [unsent, setUnsent] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);

  const choosing = candidates.length > 1;
  const total = choosing ? 5 : 4;
  const numbers: Partial<Record<Step, number>> = {
    key: 1,
    paste: 2,
    speakers: 3,
    install: choosing ? 4 : 3,
    pair: choosing ? 5 : 4,
  };
  const eyebrow = (which: Step) => t('setupStep', { n: numbers[which] ?? 0, total });

  const send = async (to: Room[]) => {
    setBusy(true);
    const missed = await hh.install(key, to);
    setUnsent((was) => {
      const next = new Set([...was].filter((id) => !to.some((r) => r.id === id)));
      for (const r of missed) next.add(r.id);
      return next;
    });
    setBusy(false);
  };
  const install = (to: Room[]) => {
    setTargets(to);
    setStep('install');
    void send(to);
  };

  // Spotify refused the key at login on one of the speakers: a new key is needed there.
  const refused = targets.some((r) => hh.setups[r.id]?.reason === 'refused');
  const installed = targets.filter((r) => arrived(hh.setups[r.id], 'install'));
  const linked = installed.filter((r) => arrived(hh.setups[r.id], 'pair'));
  useEffect(() => {
    if (step === 'pair' && refused) setStep('badKey');
    if (step === 'pair' && installed.length > 0 && linked.length === installed.length)
      setStep('done');
  }, [step, refused, installed.length, linked.length]);

  const back = () => {
    const before: Partial<Record<Step, Step>> = { paste: 'key', speakers: 'paste' };
    const to = before[step];
    if (to && step !== start) setStep(to);
    else onClose();
  };

  return (
    <SubPage open onBack={back} title={t('soloistSetUp')}>
      {step === 'key' && (
        <>
          <StepPanel
            eyebrow={eyebrow('key')}
            title={t('soloistKeyTitle')}
            lead={t('soloistKeyLead')}
          />
          <SetMenu title={t('soloistHowTo')}>
            <HowTo
              steps={[
                [t('soloistKeyStep1'), t('soloistKeyStep1Desc')],
                [t('soloistKeyStep2'), t('soloistKeyStep2Desc')],
                [t('soloistKeyStep3'), t('soloistKeyStep3Desc')],
                [t('soloistKeyStep4'), t('soloistKeyStep4Desc')],
              ]}
            />
          </SetMenu>
          <Frame row>
            <ButtonLink variant="ghost" style={s.half} href={DASHBOARD}>
              {t('soloistOpenSpotify')}
            </ButtonLink>
            <Button variant="primary" style={s.half} onPress={() => setStep('paste')}>
              {t('soloistHaveKey')}
            </Button>
          </Frame>
        </>
      )}
      {step === 'paste' && (
        <>
          <StepPanel
            eyebrow={eyebrow('paste')}
            title={t('soloistPasteTitle')}
            lead={t('soloistPasteLead')}
          >
            <LabeledField
              id="soloist-key"
              label={t('soloistKeyLabel')}
              error={key.trim() !== '' && !keyLooksRight(key) ? t('soloistKeyInvalid') : null}
            >
              <PasswordInput id="soloist-key" value={key} onChange={setKey} autoComplete="off" />
            </LabeledField>
          </StepPanel>
          <Frame>
            <Button
              wide
              variant="stockholm"
              disabled={!keyLooksRight(key) || can.length === 0}
              onPress={() => (choosing ? setStep('speakers') : install(can))}
            >
              {t('setupNext')}
            </Button>
            <View style={s.lost}>
              <ButtonLink variant="inline" href={DASHBOARD}>
                {t('soloistKeyLost')}
              </ButtonLink>
            </View>
          </Frame>
        </>
      )}
      {step === 'speakers' && (
        <>
          <StepPanel
            eyebrow={eyebrow('speakers')}
            title={t('soloistSpeakersTitle')}
            lead={t('soloistSpeakersLead')}
          />
          <SetMenu
            title={t('speakers')}
            note={t('soloistLater')}
            action={
              <TextButton onPress={() => setPicked(new Set(can.map((r) => r.id)))}>
                {t('soloistAll')}
              </TextButton>
            }
          >
            {candidates.map((room) => {
              const ok = can.includes(room);
              const on = ok && picked.has(room.id);
              return (
                <Tap
                  key={room.id}
                  role="checkbox"
                  checked={on}
                  disabled={!ok}
                  onPress={() =>
                    setPicked((was) => {
                      const next = new Set(was);
                      if (on) next.delete(room.id);
                      else next.add(room.id);
                      return next;
                    })
                  }
                  style={[sp.row, s.pick, !ok && sp.off]}
                >
                  <Disc model={room.model} small />
                  <View style={sp.text}>
                    <Text style={sp.name}>{room.name}</Text>
                    <Text style={s.line}>{pickLine(room, ok, t)}</Text>
                  </View>
                  {ok && <Checkbox checked={on} strong />}
                </Tap>
              );
            })}
          </SetMenu>
          <Frame>
            <Button
              wide
              variant="stockholm"
              disabled={picked.size === 0}
              onPress={() => install(can.filter((r) => picked.has(r.id)))}
            >
              {t('soloistInstallOn', { n: picked.size })}
            </Button>
          </Frame>
        </>
      )}
      {step === 'install' && (
        <InstallStep
          hh={hh}
          eyebrow={eyebrow('install')}
          targets={targets}
          unsent={unsent}
          busy={busy}
          onAgain={(room) => void send([room])}
          onNext={() => setStep('pair')}
        />
      )}
      {step === 'pair' && (
        <>
          <StepPanel
            eyebrow={eyebrow('pair')}
            title={t('soloistPairTitle')}
            lead={t('soloistPairLead')}
          />
          <SetMenu>
            <HowTo
              steps={[
                [t('soloistPair1'), t('soloistPair1Desc')],
                [t('soloistPair2'), t('soloistPair2Desc')],
                [t('soloistPair3'), t('soloistPair3Desc')],
              ]}
            />
          </SetMenu>
          <SetMenu title={t('soloistLinkedCount', { n: linked.length, total: installed.length })}>
            {installed.map((room) => (
              <SpeakerRow key={room.id} room={room} line={said(hh.setups[room.id], 'pair', t)} />
            ))}
          </SetMenu>
          <Frame row>
            <Button variant="ghost" style={s.half} onPress={onClose}>
              {t('soloistRestLater')}
            </Button>
            <ButtonLink variant="primary" style={s.half} href={SPOTIFY_APP}>
              {t('soloistOpenApp')}
            </ButtonLink>
          </Frame>
        </>
      )}
      {step === 'done' && (
        <>
          <SetMenu>
            <View role="status" style={s.done}>
              <Icon.check
                width={40}
                height={40}
                strokeWidth={2.2}
                style={{ display: 'block', color: LIVE }}
              />
              <Text role="heading" aria-level={2} style={s.doneTitle}>
                {t('soloistDoneTitle')}
              </Text>
              <Text style={s.doneLead}>
                {t('soloistDoneLead', {
                  names: listed(
                    linked.map((r) => r.name),
                    t
                  ),
                  n: linked.length,
                })}
              </Text>
            </View>
          </SetMenu>
          <Frame>
            <Button wide variant="stockholm" onPress={onClose}>
              {t('done')}
            </Button>
          </Frame>
        </>
      )}
      {step === 'badKey' && (
        <>
          <StepPanel
            eyebrow={eyebrow('pair')}
            title={t('soloistBadKeyTitle')}
            lead={t('soloistBadKeyLead')}
          />
          <Hint error role="alert" followed>
            {t('soloistBadKeyCheck')}
          </Hint>
          <Frame row>
            <Button variant="ghost" style={s.half} onPress={() => setStep('key')}>
              {t('soloistNewKey')}
            </Button>
            <Button
              variant="primary"
              style={s.half}
              onPress={() => {
                setKey('');
                setStep('paste');
              }}
            >
              {t('soloistPasteAgain')}
            </Button>
          </Frame>
        </>
      )}
    </SubPage>
  );
}

// Step 4: each speaker fetches the player; one that failed can try again, and the others go
// on without it.
function InstallStep({
  hh,
  eyebrow,
  targets,
  unsent,
  busy,
  onAgain,
  onNext,
}: {
  readonly hh: HouseholdSpotify;
  readonly eyebrow: string;
  readonly targets: Room[];
  readonly unsent: ReadonlySet<string>;
  readonly busy: boolean;
  readonly onAgain: (room: Room) => void;
  readonly onNext: () => void;
}): ReactElement {
  const { t } = useI18n();
  const lineOf = (room: Room) =>
    unsent.has(room.id)
      ? { text: t('soloistNotSent'), tone: 'bad' as const }
      : said(hh.setups[room.id], 'install', t);
  const failed = targets.filter((r) => lineOf(r).tone === 'bad');
  const ok = targets.filter((r) => arrived(hh.setups[r.id], 'install') && !unsent.has(r.id));
  const waiting = targets.length - failed.length - ok.length;
  const someFailed = failed.length > 0 && waiting === 0;
  return (
    <>
      <StepPanel
        eyebrow={eyebrow}
        title={
          someFailed ? t('soloistFailedTitle', { n: failed.length }) : t('soloistInstallTitle')
        }
        lead={someFailed ? t('soloistFailedLead') : t('soloistInstallLead')}
      />
      <SetMenu title={t('speakers')}>
        {targets.map((room) => {
          const line = lineOf(room);
          return (
            <SpeakerRow
              key={room.id}
              room={room}
              line={line}
              end={
                line.tone === 'bad' ? (
                  <TextButton disabled={busy} onPress={() => onAgain(room)}>
                    {t('soloistAgain')}
                  </TextButton>
                ) : undefined
              }
            />
          );
        })}
      </SetMenu>
      <Frame>
        <Button wide variant="stockholm" disabled={ok.length === 0} onPress={onNext}>
          {failed.length > 0 ? t('soloistContinueWith', { n: ok.length }) : t('soloistContinue')}
        </Button>
      </Frame>
    </>
  );
}
