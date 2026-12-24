// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import type { Playback } from '../../../hooks/usePlayback';
import { useScenes } from '../../../hooks/useScenes';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import { useI18n } from '../../../lib/i18n';
import { sceneTitle, type ScenePlace } from './place';
import { SceneEdit } from './SceneEdit';
import { ScenePreset } from './ScenePreset';

// A scene to make, to change or to put on a preset, as a main page: a new one goes on to the
// presets once it is kept.
export function ScenePages({
  place,
  onPlace,
  onMenu,
  askFirst,
  selected,
  playback,
}: {
  readonly place: ScenePlace;
  readonly onPlace: (place: ScenePlace | null) => void;
  readonly onMenu: () => void;
  // Holds the question to answer before another page takes the place of this one.
  readonly askFirst: (ask: ((go: () => void) => void) | null) => void;
  readonly selected: SelectedRoom;
  readonly playback: Pick<Playback, 'playScene' | 'storeScene'>;
}): ReactElement {
  const { t } = useI18n();
  // The speaker it was opened on keeps it, whichever is picked meanwhile: they share them all.
  const [speaker] = useState(selected.speaker);
  const { save } = useScenes(speaker);
  const page = { title: sceneTitle(place, t), onMenu, onClose: () => onPlace(null), selected };
  if (place.kind === 'edit') {
    const { scene } = place;
    return (
      <SceneEdit
        {...page}
        scene={scene}
        askFirst={askFirst}
        onSave={async (next) => {
          const kept = await save(next);
          onPlace(scene ? null : { kind: 'preset', scene: kept, made: true });
        }}
      />
    );
  }
  const { scene, made } = place;
  return (
    <ScenePreset
      {...page}
      scene={scene}
      made={made}
      onStart={() => {
        onPlace(null);
        void playback.playScene(scene);
      }}
      onStore={async (slot) => playback.storeScene(slot, scene)}
    />
  );
}
