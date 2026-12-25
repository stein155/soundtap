// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useId, useRef, useState, type ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../atoms/Icon';
import { Slider } from '../../atoms/Slider';
import { TextButton } from '../../atoms/TextButton';
import { Hint } from '../../atoms/Hint';
import { Rows } from '../../molecules/SetMenu';
import { useI18n, type I18nKey } from '../../../lib/i18n';
import { findBluetoothOutputs } from '../../../lib/api/multiroom';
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
import { useOthers, type OthersCalls } from './useOthers';

// The picture of each kind of device; a kind this page does not know yet is a speaker.
const PICTURE: Partial<Record<string, IconName>> = {
  snapcast: 'speaker',
  airplay: 'airplay',
  bluetooth: 'bluetooth',
};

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
  phone: 'outputPhone',
};
// How long the leader looks for Bluetooth devices after it is asked (btout.ScanTime), and a
// read of its list after that.
const BT_SEARCH_MS = 16000;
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
  bt: { paddingTop: 16, paddingBottom: 4 },
});

// The Bluetooth search of a leader whose speaker can send to Bluetooth devices: asked for
// by the owner alone, as it takes the radio for a while. `found` is false once a search
// brought no new device.
function useBluetoothSearch(lead: Room, others: MultiroomClient[], reload: () => Promise<void>) {
  const speaker = speakerArg(lead);
  const [able, setAble] = useState(true);
  const [looking, setLooking] = useState(false);
  const [found, setFound] = useState(true);
  const before = useRef<Set<string> | null>(null);
  const bluetooth = others.filter((d) => d.kind === 'bluetooth').map((d) => d.id);

  useEffect(() => {
    if (!looking) return undefined;
    const timer = setTimeout(() => {
      void reload().finally(() => setLooking(false));
    }, BT_SEARCH_MS);
    return () => clearTimeout(timer);
  }, [looking, reload]);

  // Once the search is over: did it bring a device that was not listed before it?
  const seen = bluetooth.join(' ');
  useEffect(() => {
    if (looking || !before.current) return;
    const had = before.current;
    before.current = null;
    setFound(seen.split(' ').some((id) => id !== '' && !had.has(id)));
  }, [looking, seen]);

  return {
    able: able && lead.sources.includes('BLUETOOTH'),
    looking,
    found,
    search: () => {
      before.current = new Set(bluetooth);
      setFound(true);
      setLooking(true);
      void findBluetoothOutputs(speaker).then((ok) => {
        if (ok) return;
        setAble(false);
        setLooking(false);
        before.current = null;
      });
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

// One other device's row, with what it offers under it.
function Other({
  d,
  first,
  calls,
}: {
  readonly d: MultiroomClient;
  readonly first: boolean;
  readonly calls: OthersCalls;
}): ReactElement {
  const { t } = useI18n();
  const { full, toggle, volume, mute, delay, forget } = calls;
  const Picture = Icon[PICTURE[d.kind] ?? 'speaker'];
  const note = noteOf(d);
  return (
    <Member
      first={first}
      picture={
        <View aria-hidden style={[sp.disc, sp.smallDisc, s.picture]}>
          <Picture width={24} height={24} style={{ display: 'block', color: color.ink }} />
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
      {full === d.id && (
        <View style={sp.vol}>
          <Hint error role="alert">
            {t('outputFull')}
          </Hint>
        </View>
      )}
      {d.state !== undefined && d.member && d.connected && (
        <Delay name={d.name} ms={d.delayMs ?? 0} onChange={(v) => delay(d, v)} />
      )}
      {(!d.connected || (d.kind === 'bluetooth' && !d.member)) && (
        <View style={[sp.vol, s.forget]}>
          <TextButton label={t('forgetNamed', { name: d.name })} onPress={() => forget(d)}>
            {t('wifiForget')}
          </TextButton>
        </View>
      )}
    </Member>
  );
}

// The Snapcast app on a phone or TV, snapclient on a computer, an AirPlay speaker of
// another maker, a Cast device and a Bluetooth speaker, playing along with the leader:
// folded away under one bar until asked for, and not there at all while there are none and
// the leader cannot send to Bluetooth. Each row is a speaker's row: a switch, its volume with
// a mute, and for one that is gone, forget; a Bluetooth device can be forgotten whenever it
// is off, which unpairs it. An output the leader plays to itself (a row with a state) also
// has its delay, for the buffer of its own it plays behind. Under the rows, a leader that
// can send to Bluetooth offers a search for a Bluetooth speaker to add.
export function Others({ lead }: { readonly lead: Room }): ReactElement | null {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rotate = useTurn(open ? 180 : 0, 'fast');
  const panel = useId();
  const calls = useOthers(lead);
  const { others } = calls;
  const bt = useBluetoothSearch(lead, others, calls.reload);
  if (others.length === 0 && !bt.able) return null;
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
          <Text style={s.count}>{others.length > 0 ? others.length : ''}</Text>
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
          {others.length > 0 && (
            <Rows>
              {others.map((d, i) => (
                <Other key={d.id} d={d} first={i === 0} calls={calls} />
              ))}
            </Rows>
          )}
          {bt.able && (
            <View style={s.bt}>
              <TextButton onPress={bt.search} disabled={bt.looking}>
                {t('btOutputAdd')}
              </TextButton>
              {bt.looking && <Hint role="status">{t('btOutputLooking')}</Hint>}
              {!bt.looking && !bt.found && <Hint role="status">{t('btOutputNone')}</Hint>}
            </View>
          )}
        </View>
      )}
    </View>
  );
}
