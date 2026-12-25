// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useId, useRef, useState, type ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../atoms/Icon';
import { Slider } from '../../atoms/Slider';
import { TextButton } from '../../atoms/TextButton';
import { Rows } from '../../molecules/SetMenu';
import { useI18n, type I18nKey } from '../../../lib/i18n';
import {
  findOutputs,
  forgetClient,
  getMultiroom,
  setClientDelay,
  setClientMember,
  setClientVolume,
} from '../../../lib/api/multiroom';
import { createLatestSender } from '../../../lib/latestSender';
import type { MultiroomClient } from '../../../lib/types';
import { speakerArg } from '../../../hooks/rooms/household';
import { usePageVisible } from '../../../hooks/usePageVisible';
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
const PICTURE: Partial<Record<string, IconName>> = { snapcast: 'speaker', airplay: 'airplay' };

// What the line under an output's name says of its state; playing and waiting for sound
// need no line.
const STATE: Partial<Record<string, I18nKey>> = {
  connecting: 'connecting',
  unreachable: 'offline',
  busy: 'outputBusy',
  refused: 'outputRefused',
  lost: 'outputLost',
  late: 'outputLate',
  moved: 'outputMoved',
};
// The furthest an output's delay goes either way, the leader's own limit.
const MAX_DELAY_MS = 1000;
const signed = (ms: number) => `${ms > 0 ? '+' : ''}${ms} ms`;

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
  delay: { paddingBottom: 12 },
  delayHead: { ...asDiv, flexDirection: 'row', justifyContent: 'space-between' },
  delayText: { ...inheritFont, fontSize: 12, color: color.ink3 },
  wrap: { ...asDiv, marginTop: 16 },
});

// A speaker has a deviceId, also on a leader from before kind.
const isOther = (c: MultiroomClient) => !c.deviceId && c.kind !== 'soundtap' && !c.current;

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
    if (!mine || !recent) return row;
    const { member, percent, muted, delayMs } = mine;
    return { ...row, member, percent, muted, ...(delayMs === undefined ? {} : { delayMs }) };
  });
}

// The rows of the leader's list that are not SoundTap speakers, with their calls, read
// again every few seconds.
function useOthers(lead: Room) {
  const speaker = speakerArg(lead);
  // The rows together with the speaker they came from, so that a list from the speaker
  // shown before is never shown for this one.
  const [read, setRead] = useState<{ speaker: string; rows: MultiroomClient[] } | null>(null);
  const rows = read?.speaker === speaker ? read.rows : null;
  const setRows = useCallback(
    (next: (shown: MultiroomClient[] | null) => MultiroomClient[] | null) =>
      setRead((last) => {
        const shown = next(last?.speaker === speaker ? last.rows : null);
        return shown ? { speaker, rows: shown } : null;
      }),
    [speaker]
  );
  const touched = useRef(new Map<string, number>());
  const senders = useRef(new Map<string, (v: { percent: number; muted: boolean }) => void>());
  const delays = useRef(new Map<string, (ms: number) => void>());
  const visible = usePageVisible();
  // The speaker shown now; a read for another one that comes back late is dropped.
  const live = useRef(speaker);

  const load = useCallback(async () => {
    // Each read also asks the leader to keep looking for outputs of another kind, so it
    // only looks while this page is open.
    void findOutputs(speaker);
    const list = await getMultiroom(speaker);
    if (list && live.current === speaker) setRows((shown) => merge(list, shown, touched.current));
  }, [speaker, setRows]);

  // Read now and every few seconds, but not while the page is out of sight.
  useEffect(() => {
    live.current = speaker;
    if (!visible) return undefined;
    void load();
    const timer = setInterval(() => {
      void load();
    }, POLL_MS);
    return () => clearInterval(timer);
  }, [load, speaker, visible]);

  const patch = (id: string, over: Partial<MultiroomClient>) => {
    touched.current.set(id, Date.now());
    setRows((shown) => shown?.map((r) => (r.id === id ? { ...r, ...over } : r)) ?? shown);
  };
  // After a call that failed, show what the leader has, not what was set here.
  const again = () => {
    touched.current.clear();
    void load();
  };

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
  const sendDelay = (id: string, delayMs: number) => {
    patch(id, { delayMs });
    const key = `${speaker} ${id}`;
    let send = delays.current.get(key);
    if (!send) {
      send = createLatestSender(async (ms: number) => setClientDelay(id, ms, speaker), again);
      delays.current.set(key, send);
    }
    send(delayMs);
  };

  return {
    others: (rows ?? []).filter(isOther),
    toggle: (d: MultiroomClient) => {
      patch(d.id, { member: !d.member });
      setClientMember(d.id, !d.member, speaker).catch(again);
    },
    volume: (d: MultiroomClient, percent: number) => sendVolume(d.id, { percent, muted: false }),
    mute: (d: MultiroomClient) => sendVolume(d.id, { percent: d.percent, muted: !d.muted }),
    delay: (d: MultiroomClient, ms: number) => sendDelay(d.id, ms),
    forget: (d: MultiroomClient) => {
      setRows((shown) => shown?.filter((r) => r.id !== d.id) ?? shown);
      forgetClient(d.id, speaker).catch(again);
    },
  };
}

// The line under a device's name: that it is not there, or what its output is doing.
function noteOf(d: MultiroomClient): I18nKey | undefined {
  if (!d.connected) return 'notConnected';
  return d.state === undefined ? undefined : STATE[d.state];
}

// How much later than the leader an output plays, under its volume.
function Delay({
  name,
  ms,
  onChange,
}: {
  readonly name: string;
  readonly ms: number;
  readonly onChange: (ms: number) => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <View style={[sp.vol, s.delay]}>
      <View style={s.delayHead}>
        <Text style={s.delayText}>{t('outputDelay')}</Text>
        <Text style={s.delayText}>{signed(ms)}</Text>
      </View>
      <Slider
        value={ms}
        onChange={onChange}
        label={t('outputDelayOf', { name })}
        min={-MAX_DELAY_MS}
        max={MAX_DELAY_MS}
        step={10}
        origin={0}
        valueText={signed(ms)}
      />
    </View>
  );
}

// The Snapcast app on a phone or TV, snapclient on a computer, an AirPlay speaker of
// another maker and a Cast device, playing along with the leader: folded away under one bar until asked for,
// and not there at all while there are none. Each row is a speaker's row: a switch, its
// volume with a mute, and for one that is gone, forget. An output the leader plays to
// itself (a row with a state) also has its delay, for the buffer of its own it plays behind.
export function Others({ lead }: { readonly lead: Room }): ReactElement | null {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rotate = useTurn(open ? 180 : 0, 'fast');
  const panel = useId();
  const { others, toggle, volume, mute, delay, forget } = useOthers(lead);
  if (others.length === 0) return null;
  return (
    <View style={s.wrap}>
      <View role="heading" aria-level={2}>
        <Tap
          expanded={open}
          controls={open ? panel : undefined}
          onPress={() => setOpen((o) => !o)}
          style={s.bar}
        >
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
          {/* The card the speaker rows sit in, so these rows line up with them. */}
          <Rows>
            {others.map((d, i) => {
              const Picture = Icon[PICTURE[d.kind] ?? 'speaker'];
              const note = noteOf(d);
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
                  note={note && t(note)}
                  member={d.member}
                  volume={d.muted ? 0 : d.percent}
                  onToggle={() => toggle(d)}
                  onVolume={d.connected ? (v) => volume(d, v) : undefined}
                  onMute={() => mute(d)}
                  muted={d.muted}
                >
                  {d.state !== undefined && d.member && d.connected && (
                    <Delay name={d.name} ms={d.delayMs ?? 0} onChange={(v) => delay(d, v)} />
                  )}
                  {!d.connected && (
                    <View style={[sp.vol, s.forget]}>
                      <TextButton
                        label={t('forgetNamed', { name: d.name })}
                        onPress={() => forget(d)}
                      >
                        {t('wifiForget')}
                      </TextButton>
                    </View>
                  )}
                </Member>
              );
            })}
          </Rows>
        </View>
      )}
    </View>
  );
}
