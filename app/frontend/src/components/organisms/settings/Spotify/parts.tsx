// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon } from '../../../atoms/Icon';
import { Spinner } from '../../../atoms/Spinner';
import type { SpotifySetup } from '../../../../lib/types';
import { setupOf, type Answer } from '../../../../hooks/useHouseholdSpotify';
import type { Room } from '../../../../hooks/useRooms';
import type { I18nKey, TranslateFn } from '../../../../lib/i18n';
import { asDiv, color, gutter, inheritFont, leading, weight } from '../../../../ui/tokens';
import { LIVE } from '../BluetoothSettings/parts';
import { sp } from '../../SpeakersSheet/look';
import { Disc } from '../../SpeakersSheet/parts';

// Spotify's page for making a Soloist key, and Spotify itself for choosing a speaker.
export const DASHBOARD = 'https://developer.spotify.com/dashboard/soloist';
export const SPOTIFY_APP = 'https://open.spotify.com';

const s = StyleSheet.create({
  steps: { ...asDiv, gap: 14, paddingVertical: 16, paddingHorizontal: gutter },
  step: { ...asDiv, flexDirection: 'row', gap: 12 },
  number: {
    ...inheritFont,
    width: 24,
    height: 24,
    flexShrink: 0,
    borderRadius: 12,
    backgroundColor: color.surface2,
    fontSize: 12,
    lineHeight: 24,
    ...weight(700),
    textAlign: 'center',
    color: color.ink,
  },
  stepText: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0, gap: 2 },
  stepTitle: { ...inheritFont, fontSize: 15, ...weight(600), color: color.ink },
  stepDesc: { ...inheritFont, fontSize: 13, lineHeight: leading(13, 1.45), color: color.ink3 },
  line: { ...inheritFont, fontSize: 13, color: color.ink3 },
  lineBad: { color: color.danger },
  lineGood: { color: LIVE },
  row: { paddingHorizontal: gutter },
});

// A numbered how-to: each step's title with a line under it.
export function HowTo({
  steps,
}: {
  readonly steps: readonly (readonly [string, string])[];
}): ReactElement {
  return (
    <View role="list" style={s.steps}>
      {steps.map(([title, desc], i) => (
        <View role="listitem" key={title} style={s.step}>
          <Text aria-hidden style={s.number}>
            {i + 1}
          </Text>
          <View style={s.stepText}>
            <Text style={s.stepTitle}>{title}</Text>
            <Text style={s.stepDesc}>{desc}</Text>
          </View>
        </View>
      ))}
    </View>
  );
}

// What a speaker's row says about Spotify on it: while it installs, then while it waits to
// be chosen in a Spotify app.
export type Look = 'install' | 'pair';

// The reasons a speaker gives for a failed setup (soloist.Reason*); any other is a failure.
const REASON: Record<string, I18nKey> = {
  network: 'soloistWhyNetwork',
  space: 'soloistWhySpace',
  archive: 'soloistWhyArchive',
  program: 'soloistWhyProgram',
  key: 'soloistWhyKey',
  expired: 'soloistWhyExpired',
  refused: 'soloistWhyRefused',
};

export const failedBecause = (setup: SpotifySetup, t: TranslateFn): string =>
  t(REASON[setup.reason ?? ''] ?? 'soloistWhyOther');

// Whether a speaker is where the step wants it: installed, or chosen in a Spotify app.
export function arrived(answer: Answer | undefined, look: Look): boolean {
  const setup = setupOf(answer);
  if (!setup) return false;
  return look === 'pair'
    ? setup.state === 'connected'
    : ['ready', 'connected'].includes(setup.state);
}

export interface Said {
  text: string;
  tone: 'busy' | 'good' | 'bad' | 'plain';
}

// A speaker's line under its name, and how it reads: done, on its way, or failed.
export function said(answer: Answer | undefined, look: Look, t: TranslateFn): Said {
  if (answer === 'old') return { text: t('soloistOld'), tone: 'bad' };
  const setup = setupOf(answer);
  if (!setup) return { text: t('offline'), tone: 'bad' };
  if (setup.state === 'noKey') return { text: t('soloistNotYet'), tone: 'plain' };
  if (setup.state === 'failed') return { text: failedBecause(setup, t), tone: 'bad' };
  if (setup.state === 'downloading') {
    const total = setup.total ?? 0;
    if (total === 0) return { text: t('soloistPreparing'), tone: 'busy' };
    const pct = Math.floor(((setup.done ?? 0) * 100) / total);
    return { text: t('soloistDownloading', { pct }), tone: 'busy' };
  }
  if (setup.state === 'connected')
    return { text: look === 'pair' ? t('soloistLinked') : t('soloistInstalled'), tone: 'good' };
  // Ready: installed, and not chosen in a Spotify app yet.
  return look === 'pair'
    ? { text: t('soloistWaitChoose'), tone: 'busy' }
    : { text: t('soloistInstalled'), tone: 'good' };
}

// The mark at the end of a row that says how a speaker is doing: done, or on its way.
function signOf(tone: Said['tone']): ReactNode {
  if (tone === 'good')
    return (
      <Icon.check
        width={20}
        height={20}
        strokeWidth={2.2}
        style={{ display: 'block', color: LIVE }}
      />
    );
  return tone === 'busy' ? <Spinner small /> : null;
}

// A speaker in one of the lists: its drawing, its name with a line under it, and at the end
// a mark of how it is doing or what can be done about it.
export function SpeakerRow({
  room,
  line,
  end,
}: {
  readonly room: Room;
  readonly line: Said;
  readonly end?: ReactNode;
}): ReactElement {
  const mark = end ?? signOf(line.tone);
  return (
    <View style={[sp.row, sp.offPick, s.row]}>
      <Disc model={room.model} small />
      <View style={sp.text}>
        <Text style={sp.name}>{room.name}</Text>
        <Text
          style={[s.line, line.tone === 'bad' && s.lineBad, line.tone === 'good' && s.lineGood]}
        >
          {line.text}
        </Text>
      </View>
      {mark}
    </View>
  );
}
