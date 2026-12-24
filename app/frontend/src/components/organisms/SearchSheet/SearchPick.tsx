// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { SearchSheet, type SearchMode, type Service } from '.';
import { spotifyEntry, stationEntry } from '../../../lib/favorites';
import type { AlarmItem, Player } from '../../../lib/types';

export type { Service } from '.';

const MODES: Record<Service, SearchMode> = {
  tunein: { service: 'tunein' },
  spotify: { service: 'spotify' },
};
const NOTHING: Player = { status: 'idle', station: null };

// TuneIn's or Spotify's page to choose from: what is tapped is picked, not played.
export function SearchPick({
  service,
  speaker,
  onPick,
  onClose,
}: {
  readonly service: Service;
  readonly speaker: string;
  readonly onPick: (item: AlarmItem) => void;
  readonly onClose: () => void;
}): ReactElement {
  return (
    <SearchSheet
      picking
      mode={MODES[service]}
      speaker={speaker}
      player={NOTHING}
      onClose={onClose}
      onPick={(station) => onPick(stationEntry(station))}
      onPlaySpotify={async (uri, _context, item, track) => {
        onPick(spotifyEntry(uri !== undefined && track ? { ...track, uri } : item));
        return Promise.resolve();
      }}
    />
  );
}
