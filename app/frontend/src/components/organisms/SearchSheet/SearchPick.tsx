// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { SearchSheet, type SearchMode } from '.';
import { stationEntry } from '../../../lib/favorites';
import type { AlarmItem, Player } from '../../../lib/types';

const MODE: SearchMode = { service: 'tunein' };
const NOTHING: Player = { status: 'idle', station: null };

// TuneIn's page to choose from: what is tapped is picked, not played.
export function SearchPick({
  speaker,
  onPick,
  onClose,
}: {
  readonly speaker: string;
  readonly onPick: (item: AlarmItem) => void;
  readonly onClose: () => void;
}): ReactElement {
  return (
    <SearchSheet
      picking
      mode={MODE}
      speaker={speaker}
      player={NOTHING}
      onClose={onClose}
      onPick={(station) => onPick(stationEntry(station))}
    />
  );
}
