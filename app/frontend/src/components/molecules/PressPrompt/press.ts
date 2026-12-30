// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, useSyncExternalStore } from 'react';
import { useSpeakerResource } from '../../../hooks/speaker/resource';
import { ensureResource } from '../../../hooks/speaker/store';
import { onPressWait, type PressWait } from '../../../lib/base';
import { modelIcon } from '../../../lib/format';
import type { I18nKey } from '../../../lib/i18n';

// The requests that wait for a key held on a speaker.
export function useWaits(): readonly PressWait[] {
  const [waits, setWaits] = useState<readonly PressWait[]>([]);
  useEffect(() => onPressWait(setWaits), []);
  return waits;
}

// What to ask for. The SoundTouch 300 has no buttons of its own: there it is a preset held on its
// remote with the soundbar on, as the soundbar shows a hold only then (soundtapd's lpm.Remote).
export function useAsking(speaker: string): I18nKey {
  const settings = useSpeakerResource('settings', speaker);
  useEffect(() => {
    void ensureResource('settings', speaker);
  }, [speaker]);
  return modelIcon(settings?.model) === 'st300' ? 'pressToConfirmRemote' : 'pressToConfirm';
}

// The speaker whose sheet asks for the key itself (PressHere): the prompt keeps quiet about it.
let here: string | null = null;
const hereListeners = new Set<() => void>();
const subscribeHere = (fn: () => void) => {
  hereListeners.add(fn);
  return () => {
    hereListeners.delete(fn);
  };
};
export function setPressHere(speaker: string | null): void {
  here = speaker;
  hereListeners.forEach((fn) => fn());
}
export const usePressHere = (): string | null => useSyncExternalStore(subscribeHere, () => here);
