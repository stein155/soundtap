// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import { getLipSync, getSoundbarChoice, getTone } from '../../../../lib/api/settings';
import { getChannel, type Channel } from '../../../../lib/api/multiroom';
import type { Tone } from '../../../../lib/types';

// What the Sound page shows of the speaker's own answers, each null where it has none.
export interface SoundReads {
  tone: Tone | null;
  audioMode: string | null;
  cecMode: string | null;
  hdmiInput: string | null;
  lipSync: { ms: number | null; max: number } | null;
  channel: Channel | null;
}

const NOTHING: SoundReads = {
  tone: null,
  audioMode: null,
  cecMode: null,
  hdmiInput: null,
  lipSync: null,
  channel: null,
};

// The first read of the tone only wakes the soundbar's answer, so it is asked again once if
// it had none.
const TONE_AGAIN_MS = 1500;

async function readTone(speaker: string | undefined, live: () => boolean): Promise<Tone | null> {
  const first = await getTone(speaker);
  if (first || !live()) return first;
  await new Promise((resolve) => {
    setTimeout(resolve, TONE_AGAIN_MS);
  });
  return live() ? getTone(speaker) : null;
}

// Every read the Sound page needs, together: a soundbar's tone, its choices and its lip
// sync, or the stereo switch of a speaker that has one. undefined until all have answered,
// so the page shows once, whole. Each card used to read its own and come in when it had
// it: the page filled in four steps, under group titles with nothing in them yet, every
// group pushed down by the one that came in above it. A switch to another speaker waits
// for its own answers rather than showing the last one's.
export function useSoundReads(
  speaker: string | undefined,
  bar: boolean,
  mono: boolean
): SoundReads | undefined {
  const key = `${String(speaker)}|${String(bar)}|${String(mono)}`;
  const asks = bar || mono;
  const [read, setRead] = useState<{ key: string; reads: SoundReads } | null>(null);
  useEffect(() => {
    if (!asks) return undefined;
    let alive = true;
    const live = () => alive;
    const none = Promise.resolve(null);
    void Promise.all([
      bar ? readTone(speaker, live) : none,
      bar ? getSoundbarChoice('audio-mode', speaker) : none,
      bar ? getSoundbarChoice('cec-mode', speaker) : none,
      bar ? getSoundbarChoice('hdmi-input', speaker) : none,
      bar ? getLipSync(speaker) : none,
      mono ? getChannel(speaker) : none,
    ]).then(([tone, audioMode, cecMode, hdmiInput, lipSync, channel]) => {
      if (alive) setRead({ key, reads: { tone, audioMode, cecMode, hdmiInput, lipSync, channel } });
    });
    return () => {
      alive = false;
    };
  }, [key, asks, bar, mono, speaker]);
  // Bass alone is known already: nothing to wait for.
  if (!asks) return NOTHING;
  return read?.key === key ? read.reads : undefined;
}
