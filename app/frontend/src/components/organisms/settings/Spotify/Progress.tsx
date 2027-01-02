// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button, ButtonLink } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Icon } from '../../../atoms/Icon';
import { TextButton } from '../../../atoms/TextButton';
import { Frame } from '../../../molecules/SaveBar';
import { SetMenu } from '../../../molecules/SetMenu';
import type { HouseholdSpotify } from '../../../../hooks/useHouseholdSpotify';
import type { Room } from '../../../../hooks/useRooms';
import { useI18n } from '../../../../lib/i18n';
import { listed } from '../../../../lib/scenes';
import { asDiv, color, gutter, inheritFont, leading, weight } from '../../../../ui/tokens';
import { LIVE } from '../BluetoothSettings/parts';
import { StepPanel } from '../Mqtt/parts';
import { HowTo, SPOTIFY_APP, SpeakerRow, arrived, said } from './parts';
import { half } from './Steps';

// The steps from the install on: the install per speaker, choosing them in the Spotify app,
// and the end, or a key Spotify refused.

const s = StyleSheet.create({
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

// Step 4: each speaker fetches the player; one that failed can try again, and the others go
// on without it.
export function InstallStep({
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

// Step 5: each installed speaker chosen once in the Spotify app, linked as it happens.
export function PairStep({
  hh,
  eyebrow,
  installed,
  linked,
  onClose,
}: {
  readonly hh: HouseholdSpotify;
  readonly eyebrow: string;
  readonly installed: Room[];
  readonly linked: Room[];
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <StepPanel eyebrow={eyebrow} title={t('soloistPairTitle')} lead={t('soloistPairLead')} />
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
        <Button variant="ghost" style={half.button} onPress={onClose}>
          {t('soloistRestLater')}
        </Button>
        <ButtonLink variant="primary" style={half.button} href={SPOTIFY_APP}>
          {t('soloistOpenApp')}
        </ButtonLink>
      </Frame>
    </>
  );
}

// Every installed speaker is linked.
export function DoneStep({
  linked,
  onClose,
}: {
  readonly linked: Room[];
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  const names = listed(
    linked.map((r) => r.name),
    t
  );
  return (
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
          <Text style={s.doneLead}>{t('soloistDoneLead', { names, n: linked.length })}</Text>
        </View>
      </SetMenu>
      <Frame>
        <Button wide variant="stockholm" onPress={onClose}>
          {t('done')}
        </Button>
      </Frame>
    </>
  );
}

// Spotify refused the key at login: paste it again, or make a new one.
export function BadKeyStep({
  eyebrow,
  onNewKey,
  onPasteAgain,
}: {
  readonly eyebrow: string;
  readonly onNewKey: () => void;
  readonly onPasteAgain: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <StepPanel eyebrow={eyebrow} title={t('soloistBadKeyTitle')} lead={t('soloistBadKeyLead')} />
      <Hint error role="alert" followed>
        {t('soloistBadKeyCheck')}
      </Hint>
      <Frame row>
        <Button variant="ghost" style={half.button} onPress={onNewKey}>
          {t('soloistNewKey')}
        </Button>
        <Button variant="primary" style={half.button} onPress={onPasteAgain}>
          {t('soloistPasteAgain')}
        </Button>
      </Frame>
    </>
  );
}
