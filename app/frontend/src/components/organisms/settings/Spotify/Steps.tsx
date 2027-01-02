// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button, ButtonLink } from '../../../atoms/Button';
import { Checkbox } from '../../../atoms/Checkbox';
import { TextButton } from '../../../atoms/TextButton';
import { Frame } from '../../../molecules/SaveBar';
import { LabeledField } from '../../../molecules/LabeledField';
import { PasswordInput } from '../../../molecules/PasswordInput';
import { SetMenu } from '../../../molecules/SetMenu';
import type { Answer, HouseholdSpotify } from '../../../../hooks/useHouseholdSpotify';
import type { Room } from '../../../../hooks/useRooms';
import { keyLooksRight } from '../../../../lib/api';
import { useI18n, type TranslateFn } from '../../../../lib/i18n';
import { InlineLink } from '../../../../ui/InlineLink';
import { Tap } from '../../../../ui/Tap';
import { asDiv, color, gutter, inheritFont } from '../../../../ui/tokens';
import { StepPanel } from '../Mqtt/parts';
import { sp } from '../../SpeakersSheet/look';
import { Disc } from '../../SpeakersSheet/parts';
import { DASHBOARD, HowTo } from './parts';

// The steps before the install: make a key, paste it, pick the speakers.

export const half = StyleSheet.create({ button: { flexGrow: 1, flexShrink: 1, flexBasis: '0%' } });

const s = StyleSheet.create({
  lost: { ...asDiv, alignItems: 'center', justifyContent: 'center', minHeight: 44, marginTop: 6 },
  lostText: { ...inheritFont, fontSize: 14, color: color.ink2 },
  pick: { paddingHorizontal: gutter },
  hovered: { backgroundColor: color.surface2 },
  pressed: { backgroundColor: color.press },
  line: { ...inheritFont, fontSize: 13, color: color.ink3 },
});

// Step 1: how to make a key on Spotify's site.
export function KeyStep({
  eyebrow,
  onNext,
}: {
  readonly eyebrow: string;
  readonly onNext: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <StepPanel eyebrow={eyebrow} title={t('soloistKeyTitle')} lead={t('soloistKeyLead')} />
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
        <ButtonLink variant="ghost" style={half.button} href={DASHBOARD}>
          {t('soloistOpenSpotify')}
        </ButtonLink>
        <Button variant="primary" style={half.button} onPress={onNext}>
          {t('soloistHaveKey')}
        </Button>
      </Frame>
    </>
  );
}

// Step 2: the key, checked only for its form; Spotify itself checks it at login.
export function PasteStep({
  eyebrow,
  apiKey,
  onKey,
  canSend,
  onNext,
}: {
  readonly eyebrow: string;
  readonly apiKey: string;
  readonly onKey: (key: string) => void;
  // Whether any speaker can take the key now.
  readonly canSend: boolean;
  readonly onNext: () => void;
}): ReactElement {
  const { t } = useI18n();
  const wrong = apiKey.trim() !== '' && !keyLooksRight(apiKey);
  return (
    <>
      <StepPanel eyebrow={eyebrow} title={t('soloistPasteTitle')} lead={t('soloistPasteLead')}>
        <LabeledField
          id="soloist-key"
          label={t('soloistKeyLabel')}
          error={wrong ? t('soloistKeyInvalid') : null}
        >
          <PasswordInput id="soloist-key" value={apiKey} onChange={onKey} autoComplete="off" />
        </LabeledField>
      </StepPanel>
      <Frame>
        <Button
          wide
          variant="stockholm"
          disabled={!keyLooksRight(apiKey) || !canSend}
          onPress={onNext}
        >
          {t('setupNext')}
        </Button>
        <View style={s.lost}>
          <Text style={s.lostText}>
            <InlineLink href={DASHBOARD}>{t('soloistKeyLost')}</InlineLink>
          </Text>
        </View>
      </Frame>
    </>
  );
}

// The speaker's own line in the list of speakers to pick: this one, its model, or why not.
function pickLine(room: Room, answer: Answer | undefined, t: TranslateFn): string {
  if (answer === 'old') return t('soloistOld');
  if (!room.online || !answer) return t('offline');
  return room.self ? t('soloistThisSpeaker') : room.model;
}

// Step 3: the speakers the key goes to, all picked at first; one that cannot take it now
// (offline, too old) is shown but cannot be picked.
export function SpeakersStep({
  eyebrow,
  hh,
  candidates,
  can,
  onInstall,
}: {
  readonly eyebrow: string;
  readonly hh: HouseholdSpotify;
  readonly candidates: Room[];
  readonly can: Room[];
  readonly onInstall: (to: Room[]) => void;
}): ReactElement {
  const { t } = useI18n();
  const [picked, setPicked] = useState<ReadonlySet<string>>(() => new Set(can.map((r) => r.id)));
  const flip = (id: string) =>
    setPicked((was) => {
      const next = new Set(was);
      if (was.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  return (
    <>
      <StepPanel
        eyebrow={eyebrow}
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
              onPress={() => flip(room.id)}
              style={[sp.row, s.pick, !ok && sp.off]}
              hoveredStyle={s.hovered}
              pressedStyle={s.pressed}
            >
              <Disc model={room.model} small />
              <View style={sp.text}>
                <Text style={sp.name}>{room.name}</Text>
                <Text style={s.line}>{pickLine(room, hh.setups[room.id], t)}</Text>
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
          onPress={() => onInstall(can.filter((r) => picked.has(r.id)))}
        >
          {t('soloistInstallOn', { n: picked.size })}
        </Button>
      </Frame>
    </>
  );
}
