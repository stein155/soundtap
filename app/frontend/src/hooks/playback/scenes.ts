// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { Dispatch, SetStateAction } from 'react';
import { startScene } from '../../lib/api';
import { statusOf } from '../../lib/failure';
import { sceneMissing } from '../../lib/scenes';
import type { Scene } from '../../lib/types';
import type { Block } from '../useErrorReporter';
import type { PlaybackContext } from './context';

// What a start needs to know of a scene: which it is, and what to call it when it fails.
export type SceneRef = Pick<Scene, 'id' | 'name'>;

// Starts a scene, from Home or from the preset it is on, and names the speakers it goes
// without. setStarting holds the one on its way: the last that was tapped.
export function sceneStarter(
  { live, speaker, roomsState, notify, t, begin, settle }: PlaybackContext,
  setStarting: Dispatch<SetStateAction<string>>,
  block?: Block
): (scene: SceneRef) => Promise<void> {
  return async ({ id, name }) => {
    const key = `${speaker}|scene:${id}`;
    if (!begin(key)) return;
    setStarting(id);
    live.nudge();
    try {
      const missing = sceneMissing(await startScene(id, speaker), t);
      if (missing !== '') notify?.(missing);
      void roomsState.refresh();
    } catch (err) {
      // One started after it took its place, and speaks for itself.
      if (statusOf(err) !== 409) block?.(t('sceneFailed', { name }));
    } finally {
      settle(key);
      // One started after this one is still on its way.
      setStarting((now) => (now === id ? '' : now));
    }
  };
}
