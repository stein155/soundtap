// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState } from 'react';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import type { AlarmItem, Scene } from '../../../lib/types';
import { newScene, partsOf, type Part } from './draft';

type Change = Pick<Part, 'on' | 'volume'>;

export interface Draft {
  readonly name: string;
  readonly setName: (name: string) => void;
  readonly item: AlarmItem | null;
  readonly setItem: (item: AlarmItem) => void;
  readonly parts: readonly Part[];
  readonly setPart: (id: string, to: Change) => void;
  // Whether anything differs from how the page opened.
  readonly dirty: boolean;
  // The scene to keep, null while it lacks a name, music or a speaker.
  readonly scene: Scene | null;
}

// A scene as its page has it so far. It starts from the one there is, or from what plays as
// the page opens; a speaker picked later on does not start it over.
export function useDraft(stored: Scene | null, selected: SelectedRoom): Draft {
  const [first] = useState(() => stored ?? newScene(selected));
  const [name, setName] = useState(first.name);
  const [item, setItem] = useState<AlarmItem | null>(first.item);
  const [changed, setChanged] = useState<Readonly<Record<string, Change>>>({});
  const parts = partsOf(selected.rooms, first.rooms, changed);
  const before = partsOf(selected.rooms, first.rooms, {});
  const rooms = parts.flatMap(({ on, away: _, ...room }) => (on ? [room] : []));
  const ready = name.trim() !== '' && item !== null && rooms.length > 0;
  return {
    name,
    setName,
    item,
    setItem,
    parts,
    setPart: (id, to) => setChanged((all) => ({ ...all, [id]: to })),
    dirty:
      name !== first.name ||
      item !== first.item ||
      parts.some(({ on, volume }, i) => on !== before[i]?.on || volume !== before[i].volume),
    scene: ready ? { id: first.id, name: name.trim(), item, rooms } : null,
  };
}
