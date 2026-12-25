// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useId, useRef, useState, type ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../atoms/Icon';
import { TextButton } from '../../atoms/TextButton';
import { useI18n } from '../../../lib/i18n';
import {
  forgetClient,
  getMultiroom,
  setClientMember,
  setClientVolume,
} from '../../../lib/api/multiroom';
import { createLatestSender } from '../../../lib/latestSender';
import type { MultiroomClient } from '../../../lib/types';
import { speakerArg } from '../../../hooks/rooms/household';
import type { Room } from '../../../hooks/useRooms';
import { useTurn } from '../../../ui/motion';
import { Tap } from '../../../ui/Tap';
import {
  asDiv,
  asTextBlock,
  bleed,
  color,
  easeTransform,
  gutter,
  inheritFont,
  weight,
} from '../../../ui/tokens';
import { sp } from '../SpeakersSheet/look';
import { Member } from './Member';

// How often the list is read again while the group is open: a phone that starts the
// Snapcast app shows up within this.
const POLL_MS = 5000;
// A row just changed here keeps what was set for this long, so a read that left before
// the change does not move the switch or slider back.
const HOLD_MS = 3000;

// The picture of each kind of device; a kind this page does not know yet is a speaker.
const PICTURE: Partial<Record<string, IconName>> = { snapcast: 'speaker' };

const s = StyleSheet.create({
  // SetMenu's grey section bar, here a button that folds the list open.
  bar: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 51,
    marginHorizontal: bleed,
    paddingVertical: 4,
    paddingHorizontal: gutter,
    backgroundColor: color.sectionBar,
    cursor: 'pointer',
  },
  title: {
    ...asTextBlock,
    ...inheritFont,
    flexShrink: 1,
    fontSize: 13,
    ...weight(700),
    letterSpacing: 0.5,
    color: color.ink2,
  },
  count: { ...inheritFont, flexGrow: 1, fontSize: 13, color: color.ink3 },
  chevron: { ...asDiv, flexShrink: 0, ...easeTransform },
  picture: { alignItems: 'center', justifyContent: 'center' },
  forget: { paddingTop: 4, paddingBottom: 16 },
  wrap: { ...asDiv, marginTop: 16 },
});

const isOther = (c: MultiroomClient) => c.kind !== 'soundtap' && !c.current;

// What a read brings, except on the rows changed here a moment ago.
function merge(
  read: MultiroomClient[],
  shown: MultiroomClient[] | null,
  touched: Map<string, number>
): MultiroomClient[] {
  const now = Date.now();
  return read.map((row) => {
    const mine = shown?.find((r) => r.id === row.id);
    const recent = (touched.get(row.id) ?? 0) > now - HOLD_MS;
    return mine && recent
      ? { ...row, member: mine.member, percent: mine.percent, muted: mine.muted }
      : row;
  });
}

// The rows of the leader's list that are not SoundTap speakers, with their calls, read
// again every few seconds.
function useOthers(lead: Room) {
  const speaker = speakerArg(lead);
  const [rows, setRows] = useState<MultiroomClient[] | null>(null);
  const touched = useRef(new Map<string, number>());
  const senders = useRef(new Map<string, (v: { percent: number; muted: boolean }) => void>());

  const read = useCallback(async () => {
    const list = await getMultiroom(speaker);
    if (list) setRows((shown) => merge(list, shown, touched.current));
  }, [speaker]);

  useEffect(() => {
    setRows(null);
    void read();
    const timer = setInterval(() => void read(), POLL_MS);
    return () => clearInterval(timer);
  }, [read]);

  const patch = (id: string, over: Partial<MultiroomClient>) => {
    touched.current.set(id, Date.now());
    setRows((shown) => shown?.map((r) => (r.id === id ? { ...r, ...over } : r)) ?? shown);
  };
  const again = () => void read();

  const sendVolume = (id: string, volume: { percent: number; muted: boolean }) => {
    patch(id, volume);
    const key = `${speaker} ${id}`;
    let send = senders.current.get(key);
    if (!send) {
      send = createLatestSender(
        async (v: { percent: number; muted: boolean }) => setClientVolume(id, v, speaker),
        again
      );
      senders.current.set(key, send);
    }
    send(volume);
  };

  return {
    others: (rows ?? []).filter(isOther),
    toggle: (d: MultiroomClient) => {
      patch(d.id, { member: !d.member });
      setClientMember(d.id, !d.member, speaker).catch(again);
    },
    volume: (d: MultiroomClient, percent: number) => sendVolume(d.id, { percent, muted: false }),
    mute: (d: MultiroomClient) => sendVolume(d.id, { percent: d.percent, muted: !d.muted }),
    forget: (d: MultiroomClient) => {
      setRows((shown) => shown?.filter((r) => r.id !== d.id) ?? shown);
      forgetClient(d.id, speaker).catch(again);
    },
  };
}

// The Snapcast app on a phone or TV, snapclient on a computer, and later other kinds of
// device, playing along with the leader: folded away under one bar until asked for, and
// not there at all while there are none. Each row is a speaker's row: a switch, its volume
// with a mute, and for one that is gone, forget.
export function Others({ lead }: { readonly lead: Room }): ReactElement | null {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rotate = useTurn(open ? 180 : 0, 'fast');
  const panel = useId();
  const { others, toggle, volume, mute, forget } = useOthers(lead);
  if (others.length === 0) return null;
  return (
    <View style={s.wrap}>
      <View role="heading" aria-level={2}>
        <Tap expanded={open} controls={panel} onPress={() => setOpen((o) => !o)} style={s.bar}>
          <Text style={s.title}>{t('otherDevices')}</Text>
          <Text style={s.count}>{others.length}</Text>
          <Animated.View style={[s.chevron, { transform: [{ rotate }] }]}>
            <Icon.chevronDown
              width={18}
              height={18}
              aria-hidden="true"
              style={{ display: 'block', color: color.ink3 }}
            />
          </Animated.View>
        </Tap>
      </View>
      {open && (
        <View nativeID={panel}>
          {others.map((d, i) => {
            const Picture = Icon[PICTURE[d.kind] ?? 'speaker'];
            return (
              <Member
                key={d.id}
                first={i === 0}
                picture={
                  <View aria-hidden style={[sp.disc, sp.smallDisc, s.picture]}>
                    <Picture
                      width={24}
                      height={24}
                      style={{ display: 'block', color: color.ink }}
                    />
                  </View>
                }
                name={d.name}
                note={d.connected ? undefined : t('notConnected')}
                member={d.member}
                volume={d.muted ? 0 : d.percent}
                onToggle={() => toggle(d)}
                onVolume={d.connected ? (v) => volume(d, v) : undefined}
                onMute={() => mute(d)}
              >
                {!d.connected && (
                  <View style={[sp.vol, s.forget]}>
                    <TextButton
                      label={t('wifiForgetNamed', { name: d.name })}
                      onPress={() => forget(d)}
                    >
                      {t('wifiForget')}
                    </TextButton>
                  </View>
                )}
              </Member>
            );
          })}
        </View>
      )}
    </View>
  );
}
