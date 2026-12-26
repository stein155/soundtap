// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, type ReactElement } from 'react';
import { Dock } from '../../components/organisms/Dock';
import { VolumePanel } from '../../components/organisms/VolumePanel/loadVolumePanel';
import {
  UpdateNotice,
  useUpdateNotice,
} from '../../components/organisms/settings/UpdateSettings/UpdateScreen';
import { TrialNotice } from '../../components/organisms/TrialSheet/notice';
import { useRoomUpdate } from '../../hooks/updates';
import { groupName } from '../../lib/rooms';
import type { Room } from '../../hooks/useRooms';
import type { useRoomVolume } from '../../hooks/useRoomVolume';
import type { Playback } from '../../hooks/usePlayback';
import { waitingFor, type SelectedRoom } from '../../hooks/useSelectedRoom';
import type { Layers } from './useLayers';

interface PlayerDockProps {
  readonly layers: Layers;
  readonly selected: SelectedRoom;
  readonly playback: Playback;
  readonly starting: boolean;
  readonly volume: ReturnType<typeof useRoomVolume>;
  readonly onMute: (room: Room) => void;
}

// The selected room's player and speaker, docked at the bottom.
export function PlayerDock({
  layers,
  selected,
  playback,
  starting,
  volume,
  onMute,
}: PlayerDockProps): ReactElement | null {
  const { lead, members, live, rooms } = selected;
  const update = useRoomUpdate(lead);
  const following = useUpdateNotice(rooms);
  // A page with a button of its own at the bottom keeps it in sight; the speaker's settings ask
  // the question themselves.
  const asks = !following && !layers.open.settings && !layers.addSpeaker;
  if (!lead) return null;
  return (
    <>
      <Dock
        lead={lead}
        members={members}
        starting={starting}
        waiting={waitingFor(live)}
        unreachable={live.unreachable}
        update={update}
        notice={asks ? <TrialNotice rooms={rooms} lead={lead} /> : <UpdateNotice rooms={rooms} />}
        onTransport={() => {
          void playback.transport();
        }}
        onPlayer={() => layers.show('nowPlaying')}
        onChoose={() => layers.show('presets')}
        onSpeaker={() => layers.show('speakers')}
        onVolume={() => layers.show('volume')}
      />
      <Suspense fallback={null}>
        <VolumePanel
          open={layers.open.volume}
          onClose={() => layers.hide('volume')}
          name={groupName(lead, members)}
          group={[lead, ...members]}
          volume={volume}
          onMute={onMute}
        />
      </Suspense>
    </>
  );
}
