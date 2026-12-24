// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useState, type ReactElement } from 'react';
import { ConfirmSheet } from '../../molecules/ConfirmSheet';
import { SheetModal } from '../../molecules/SheetModal';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import { useI18n } from '../../../lib/i18n';
import { sceneLine } from '../../../lib/scenes';
import type { Scene } from '../../../lib/types';
import type { ScenePlace } from './place';
import { SceneActions } from './SceneActions';

// Runs onGone once the sheet it is in has slid away and given the focus back.
function Gone({ onGone }: { readonly onGone: () => void }): null {
  const gone = useEffectEvent(onGone);
  useEffect(() => () => gone(), []);
  return null;
}

// What opens over Home about one scene: what can be done with it, and the question before it
// goes, from every speaker at once. The scene stays drawn while its sheet slides away.
export function SceneSheets({
  scene,
  onClose,
  selected,
  onOpen,
  onStart,
  onRemove,
}: {
  // The scene whose actions are open; null closes them.
  readonly scene: Scene | null;
  readonly onClose: () => void;
  readonly selected: SelectedRoom;
  readonly onOpen: (place: ScenePlace) => void;
  readonly onStart: (scene: Scene) => void;
  readonly onRemove: (scene: Scene) => void;
}): ReactElement | null {
  const { t } = useI18n();
  const [shown, setShown] = useState(scene);
  const [deleting, setDeleting] = useState(false);
  if (scene && scene !== shown) setShown(scene);
  // What was picked waits for the sheet to go: opened over it, the next layer would give the
  // focus back to a row that is no longer there.
  const [next, setNext] = useState<ScenePlace | 'delete' | null>(null);
  if (!shown) return null;
  const then = (picked: ScenePlace | 'delete') => () => {
    setNext(picked);
    onClose();
  };
  const go = () => {
    setNext(null);
    if (next === 'delete') setDeleting(true);
    else if (next) onOpen(next);
  };
  return (
    <>
      <SheetModal open={scene !== null} onClose={onClose} label={shown.name} frame="actions">
        <Gone onGone={go} />
        <SceneActions
          scene={shown}
          line={sceneLine(shown, selected.rooms, t)}
          speaker={selected.speaker}
          onClose={onClose}
          onStart={() => {
            onClose();
            onStart(shown);
          }}
          onEdit={then({ kind: 'edit', scene: shown })}
          onPreset={then({ kind: 'preset', scene: shown, made: false })}
          onDelete={then('delete')}
        />
      </SheetModal>
      <ConfirmSheet
        open={deleting}
        destructive
        title={t('sceneDelete')}
        body={t('sceneDeleteBody', { name: shown.name })}
        confirmLabel={t('remove')}
        onConfirm={() => onRemove(shown)}
        onClose={() => setDeleting(false)}
      />
    </>
  );
}
