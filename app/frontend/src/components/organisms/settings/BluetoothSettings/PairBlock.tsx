// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useI18n } from '../../../../lib/i18n';
import { paragraph } from '../../../../ui/roles';
import { asDiv, color, inheritFont, leading, weight } from '../../../../ui/tokens';
import { Dot, Tile } from './parts';

// How long the speaker can be found after a pair: the speaker's bluez.PairWindow.
// GET /api/bluetooth says only whether it can be found now, not until when, so the page
// counts down from the moment it opened the window itself. A window opened on the speaker
// (its Bluetooth key) shows no time.
export const PAIR_WINDOW_MS = 5 * 60_000;

// When each speaker's window, opened from this page, closes: kept while the app runs, so
// the countdown is still there when the page is opened again.
const closesAt = new Map<string, number>();

export function rememberWindow(speaker: string, at: number): void {
  closesAt.set(speaker, at);
}

export function windowOf(speaker: string): number | null {
  return closesAt.get(speaker) ?? null;
}

const s = StyleSheet.create({
  block: {
    ...asDiv,
    alignItems: 'center',
    paddingTop: 24,
    paddingHorizontal: 16,
    paddingBottom: 20,
  },
  title: { ...inheritFont, marginTop: 14, fontSize: 17, ...weight(700), color: color.ink },
  sub: { ...inheritFont, marginTop: 4, fontSize: 13, textAlign: 'center', color: color.ink3 },
  alias: { ...weight(600), color: color.ink },
  status: { ...asDiv, width: '100%', alignItems: 'center', marginTop: 14 },
  findable: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 8 },
  findableText: { ...inheritFont, fontSize: 13, ...weight(600), color: color.ink2 },
  digits: { fontVariant: ['tabular-nums'] },
  track: {
    ...asDiv,
    width: '100%',
    maxWidth: 200,
    height: 3,
    marginTop: 10,
    borderRadius: 2,
    backgroundColor: color.sectionBar,
  },
  fill: { height: '100%', borderRadius: 2, backgroundColor: color.ink },
  choose: {
    ...inheritFont,
    maxWidth: 260,
    marginTop: 12,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    textAlign: 'center',
    color: color.ink3,
  },
});

// The seconds left until `until` (ms since epoch), ticking each second; null without one,
// or once it has passed.
function useSecondsLeft(until: number | null): number | null {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (until === null) return undefined;
    const tick = () => setNow(Date.now());
    tick();
    const id = setInterval(tick, 1000);
    return () => clearInterval(id);
  }, [until]);
  if (until === null) return null;
  const left = Math.ceil((until - now) / 1000);
  return left > 0 ? Math.min(left, PAIR_WINDOW_MS / 1000) : null;
}

const clock = (seconds: number) =>
  `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;

// While the speaker can be found: a calm line with the time left and a thin line that
// shortens with it, then what to do on the phone.
function Findable({ name, until }: { readonly name: string; readonly until: number | null }) {
  const { t } = useI18n();
  const left = useSecondsLeft(until);
  const [before, after] = t('bluetoothFindableFor').split('{time}');
  return (
    <View role="status" style={s.status}>
      <View style={s.findable}>
        <Dot colour={color.ink} />
        {left === null ? (
          <Text style={s.findableText}>{t('bluetoothFindableNow')}</Text>
        ) : (
          <Text style={s.findableText}>
            {before}
            <Text style={s.digits}>{clock(left)}</Text>
            {after}
          </Text>
        )}
      </View>
      {left !== null && (
        <View aria-hidden style={s.track}>
          <View style={[s.fill, { width: `${(left * 100_000) / PAIR_WINDOW_MS}%` }]} />
        </View>
      )}
      <Text {...paragraph} style={s.choose}>
        {t('bluetoothChoose', { name })}
      </Text>
    </View>
  );
}

// The top of the page: the speaker's radio, what pairing is for, and the name phones see,
// or while it can be found, how long still and what to pick on the phone.
export function PairBlock({
  alias,
  findable,
  until,
}: {
  readonly alias: string;
  readonly findable: boolean;
  readonly until: number | null;
}): ReactElement {
  const { t } = useI18n();
  const [before, after] = t('bluetoothVisibleAs').split('{name}');
  return (
    <View role="region" aria-label={t('bluetoothPairPhone')} style={s.block}>
      <Tile icon="bluetooth" size={56} round />
      <Text role="heading" aria-level={2} style={s.title}>
        {t('bluetoothPairPhone')}
      </Text>
      {findable && <Findable name={alias || t('speaker')} until={until} />}
      {!findable && alias !== '' && (
        <Text {...paragraph} style={s.sub}>
          {before}
          <Text style={s.alias}>{alias}</Text>
          {after}
        </Text>
      )}
    </View>
  );
}
