// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { PairButton } from './PairButton';
import { Hint } from '../../../atoms/Hint';
import { Note } from '../../../atoms/Note';
import { ChoiceList } from '../../../molecules/ChoiceList';
import { ConfirmAction } from '../../../molecules/ConfirmAction';
import { ModelArt } from '../../../molecules/ModelArt';
import { SetMenu } from '../../../molecules/SetMenu';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { useRadioKeys } from '../../../../hooks/useRadioKeys';
import { useI18n } from '../../../../lib/i18n';
import { failureText } from '../../../../lib/failure';
import {
  followSpeaker,
  getChannel,
  inviteSpeaker,
  setChannel,
  type Channel,
} from '../../../../lib/api';
import { speakerArg, type Room } from '../../../../hooks/useRooms';
import { StyleSheet, Text, View } from 'react-native';
import { Tap } from '../../../../ui/Tap';
import { paragraph } from '../../../../ui/roles';
import {
  asDiv,
  asTextBlock,
  color,
  gutter,
  inheritFont,
  leading,
  radius,
  weight,
} from '../../../../ui/tokens';

// The side this speaker plays, under its bar: two halves in a grey track, the chosen one
// filled.
const st = StyleSheet.create({
  box: { ...asDiv, paddingTop: 14, paddingHorizontal: gutter, paddingBottom: 16 },
  sides: {
    ...asDiv,
    flexDirection: 'row',
    gap: 3,
    padding: 3,
    borderRadius: radius,
    backgroundColor: color.surface2,
  },
  side: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
    minHeight: 44,
    borderRadius: 5,
    cursor: 'pointer',
  },
  sideOn: { backgroundColor: color.accentFill },
  sideText: { ...inheritFont, fontSize: 14, ...weight(600), color: color.ink2 },
  sideTextOn: { color: color.onAccentFill },
  // The side's letter in a small white disc.
  letter: {
    ...asDiv,
    width: 22,
    height: 22,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    backgroundColor: color.surface,
    boxShadow: `inset 0 0 0 1px ${color.borderStrong}`,
  },
  letterOn: { boxShadow: 'none' },
  letterText: { ...inheritFont, fontSize: 11, ...weight(700), color: color.ink2 },
  letterTextOn: { color: color.ink },
  then: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 12,
    fontSize: 13,
    lineHeight: leading(13, 1.45),
    color: color.ink3,
  },
});

type Side = Extract<Channel, 'left' | 'right'>;
const other = (side: Side): Side => (side === 'left' ? 'right' : 'left');

// The speaker this one is grouped with, either way round: a pair is two speakers in one
// group, each playing one channel.
export function pairPartner(room: Room, rooms: Room[]): Room | null {
  return (
    rooms.find((r) => r.id !== room.id && (r.linkedTo === room.id || room.linkedTo === r.id)) ??
    null
  );
}

// The speakers this one can pair with: online and not in another group, as leader or as
// follower. One already following this speaker is fine, pairing just takes it over.
export function pairCandidates(room: Room, rooms: Room[]): Room[] {
  const inOtherGroup = (r: Room) =>
    (r.linkedTo !== null && r.linkedTo !== room.id) ||
    rooms.some((f) => f.linkedTo === r.id && f.id !== room.id);
  return rooms.filter((r) => r.online && r.id !== room.id && !inOtherGroup(r));
}

interface Props {
  readonly room: Room;
  readonly rooms: Room[];
  readonly onChanged: () => void;
}

// Two speakers as one stereo speaker, of any model: this one leads, the partner follows
// and plays the other channel. Volume, presets and power then act on the group.
// Pair and unpair: the partner follows this speaker and plays the other channel.
function useStereoPair(room: Room, rooms: Room[], side: Side, onChanged: () => void) {
  const { t } = useI18n();
  const speaker = speakerArg(room);
  // undefined until the speaker has said which channel it plays; null when it did not say.
  const [channel, setOwn] = useState<Channel | null | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    // An answer for the speaker before, or after leaving, does not count.
    let alive = true;
    void getChannel(speaker)
      .then((got) => {
        if (alive) setOwn(got);
      })
      .catch(() => null); // no answer: the section stays hidden, as for a speaker without channels
    return () => {
      alive = false;
    };
  }, [speaker]);

  const partner = pairPartner(room, rooms);
  const run = async (steps: () => Promise<unknown>) => {
    setBusy(true);
    setError('');
    try {
      await steps();
    } catch (e) {
      setError(failureText(e, t('stereoPairFailed'), t));
    } finally {
      // Re-read the group either way: a step that failed may still have half applied.
      onChanged();
      // No answer leaves what was known. The button must come back regardless.
      await getChannel(speaker).then(setOwn, () => null);
      setBusy(false);
    }
  };
  const pair = async (partnerRoom: Room) =>
    run(async () => {
      const them = speakerArg(partnerRoom);
      try {
        await inviteSpeaker(partnerRoom.ip, speaker);
        await setChannel(other(side), them);
        await setChannel(side, speaker);
      } catch (e) {
        // Leave no half pair behind: undo every step, each on its own.
        await Promise.allSettled([
          followSpeaker('', them),
          setChannel('stereo', them),
          setChannel('stereo', speaker),
        ]);
        throw e;
      }
    });
  const unpair = async () =>
    run(async () => {
      if (partner) {
        const follower = partner.linkedTo === room.id ? partner : room;
        await followSpeaker('', speakerArg(follower));
        await setChannel('stereo', speakerArg(partner));
      }
      await setChannel('stereo', speaker);
    });
  return { channel, partner, busy, error, pair, unpair };
}

// Which side this speaker plays, as two halves with the side's letter, and what that leaves
// the partner.
function SidePicker({
  name,
  partner,
  side,
  onChange,
}: {
  readonly name: string;
  readonly partner: string;
  readonly side: Side;
  readonly onChange: (side: Side) => void;
}) {
  const { t } = useI18n();
  const sides: Side[] = ['left', 'right'];
  const label: Record<Side, string> = { left: t('stereoSideLeft'), right: t('stereoSideRight') };
  const keys = useRadioKeys(2, sides.indexOf(side), (i) => {
    const picked = sides[i];
    if (picked) onChange(picked);
  });
  const title = t('stereoPairThis', { name });
  return (
    <SetMenu title={title}>
      <View style={st.box}>
        <View role="radiogroup" aria-label={title} style={st.sides}>
          {sides.map((s, i) => {
            const on = s === side;
            return (
              <Tap
                key={s}
                role="radio"
                checked={on}
                tabIndex={keys.tabIndex(i)}
                onKeyDown={keys.onKeyDown}
                onPress={() => onChange(s)}
                style={[st.side, on && st.sideOn]}
              >
                <View aria-hidden style={[st.letter, on && st.letterOn]}>
                  <Text style={[st.letterText, on && st.letterTextOn]}>
                    {label[s].charAt(0).toUpperCase()}
                  </Text>
                </View>
                <Text style={[st.sideText, on && st.sideTextOn]}>{label[s]}</Text>
              </Tap>
            );
          })}
        </View>
        <Text {...paragraph} style={st.then}>
          {t('stereoPairOther', {
            name: partner,
            side: side === 'left' ? t('stereo_right') : t('stereo_left'),
          })}
        </Text>
      </View>
    </SetMenu>
  );
}

export function StereoPair({ room, rooms, onChanged }: Props): ReactElement | null {
  const { t } = useI18n();
  const [side, setSide] = useState<Side>('left');
  const candidates = pairCandidates(room, rooms);
  const [pick, setPick] = useState(candidates[0]?.id ?? '');
  const { channel, partner, busy, error, pair, unpair } = useStereoPair(
    room,
    rooms,
    side,
    onChanged
  );
  const sideLabel: Record<Side, string> = { left: t('stereo_left'), right: t('stereo_right') };
  const paired = channel === 'left' || channel === 'right';

  // The page was blank until the speaker answered, then filled at once.
  if (channel === undefined) return <SettingsLoading groups={[Math.max(candidates.length, 1)]} />;
  if (channel === null) return null;
  if (paired)
    return (
      <>
        <Note intro>
          {partner
            ? t('stereoPairWith', { name: partner.name, side: sideLabel[channel] })
            : t('stereoPairAlone', { side: sideLabel[channel] })}
        </Note>
        <ConfirmAction
          label={t('stereoPairEnd')}
          warning={t('stereoPairEndWarn')}
          confirmLabel={t('stereoPairEnd')}
          disabled={busy}
          onConfirm={unpair}
        />
        {error !== '' && <Hint error>{error}</Hint>}
      </>
    );
  const chosen = candidates.find((r) => r.id === pick) ?? candidates.at(0);
  if (!chosen) return <Note intro>{t('noOtherSpeakers')}</Note>;
  return (
    <>
      <Note intro>{t('stereoPairHint')}</Note>
      <ChoiceList
        label={t('stereoPairPartner')}
        title={t('stereoPairPartner')}
        marked
        value={chosen.id}
        options={candidates.map((r) => ({
          value: r.id,
          label: r.name,
          art: <ModelArt model={r.model} />,
        }))}
        onChange={setPick}
      />
      <SidePicker name={room.name} partner={chosen.name} side={side} onChange={setSide} />
      <PairButton
        label={t('stereoPairStart')}
        busy={busy}
        error={error}
        onPress={async () => pair(chosen)}
      />
    </>
  );
}
