// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect } from 'react';
import { addScene, deleteScene, putScene } from '../lib/api';
import type { Scene } from '../lib/types';
import { useSpeakerResource } from './speaker/resource';
import { refreshResource } from './speaker/store';
import { usePageVisible } from './usePageVisible';

export interface Scenes {
  // undefined until the speaker answered, null on one whose SoundTap has no scenes.
  list: readonly Scene[] | null | undefined;
  // Keeps a scene, a new one when its id is '', and resolves to it as the speaker has it.
  // Rejects with the speaker's reason when it refuses.
  save: (scene: Scene) => Promise<Scene>;
  remove: (scene: Scene) => Promise<void>;
}

// After a failed read, when the list is read again.
const RETRY_MS = 15000;

// The household's scenes as this speaker has them; it passes a change on to the others. Read
// again whenever a page shows them, for what another phone changed meanwhile; until then they
// are as they were.
export function useScenes(speaker: string): Scenes {
  const held = useSpeakerResource('scenes', speaker);
  const visible = usePageVisible();
  useEffect(() => {
    if (!visible) return undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let live = true;
    const read = async () => {
      const answered = await refreshResource('scenes', speaker);
      if (live && !answered) {
        timer = setTimeout(() => {
          void read();
        }, RETRY_MS);
      }
    };
    void read();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [speaker, visible]);

  const save = async ({ id, ...scene }: Scene) => {
    const kept = await (id === '' ? addScene(scene, speaker) : putScene({ id, ...scene }, speaker));
    await refreshResource('scenes', speaker);
    return kept;
  };
  const remove = async ({ id }: Scene) => {
    await deleteScene(id, speaker);
    await refreshResource('scenes', speaker);
  };
  return { list: held?.list, save, remove };
}
