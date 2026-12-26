// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { EqualizerBars } from '../../atoms/EqualizerBars';
import { Icon } from '../../atoms/Icon';
import { SetMenu } from '../../molecules/SetMenu';
import { useI18n } from '../../../lib/i18n';
import { describePlayback } from '../../../lib/playback';
import { pairPartner, usePairSides } from '../../../hooks/stereoPair';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import type { Playback } from '../../../hooks/usePlayback';
import { useRoomUpdate } from '../../../hooks/updates';
import { updatingLine } from '../SpeakerBar';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { sp } from './look';
import { SpeakerActions } from './Actions';
import { PairAlone } from './PairAlone';
import { Disc, SheetBody } from './parts';

const moreGlyph = { display: 'block', color: color.ink3 } as const;

export interface SpeakersProps {
  // Closes the sheet they are in.
  readonly close: () => void;
  readonly selected: SelectedRoom;
  readonly playback: Pick<Playback, 'roomPower' | 'setSource'>;
  // Its settings, or its Stereo pair page.
  readonly onSettings: (room: Room, section?: 'stereo') => void;
  // Now playing's Group sheet, for the selected speaker.
  readonly onGroup: () => void;
}

// One speaker: its drawing, its name, what it plays (or that it is offline, or how far its
// update is), and a bar on the left of the one this page controls. A tap makes it the one;
// its ··· holds the rest.
function SpeakerRow({
  room,
  paired,
  on,
  first,
  onSelect,
  onMore,
  onPair,
}: {
  readonly room: Room;
  readonly paired: boolean;
  readonly on: boolean;
  readonly first: boolean;
  readonly onSelect: () => void;
  readonly onMore: () => void;
  readonly onPair: () => void;
}): ReactElement {
  const { t } = useI18n();
  const view = describePlayback(room.now, t, speakerArg(room));
  const update = useRoomUpdate(room);
  let status = room.online ? view.status : t('offline');
  if (update) status = updatingLine(update, t);
  return (
    <View style={[sp.block, !first && sp.between, !room.online && sp.off]}>
      <View style={sp.item}>
        <Tap
          role="radio"
          checked={on}
          disabled={!room.online}
          onPress={onSelect}
          // On a TV the remote starts on the speaker this page controls.
          preferredFocus={on}
          style={[sp.pick, !room.online && sp.offPick]}
        >
          <Disc model={room.model} />
          <View style={sp.text}>
            <Text style={sp.name}>{room.name}</Text>
            <View style={sp.now}>
              {room.online && view.live && !update && <EqualizerBars size={9} />}
              <Text numberOfLines={1} style={sp.nowText}>
                {status}
              </Text>
            </View>
          </View>
        </Tap>
        {/* A speaker that does not answer can be neither grouped nor switched. */}
        {room.online && (
          <Tap
            label={t('moreFor', { name: room.name })}
            popup="dialog"
            onPress={onMore}
            style={sp.more}
            pressedStyle={sp.morePressed}
          >
            <Icon.more width={20} height={20} style={moreGlyph} />
          </Tap>
        )}
      </View>
      <PairAlone room={room} paired={paired} onOpen={onPair} />
      {on && <View testID="chosen-speaker" style={sp.chosen} />}
    </View>
  );
}

// Every speaker as a row (its drawing, what it plays, a bar on the one selected), each with a
// ··· for its settings, its group and its power.
export function Speakers({
  close,
  selected,
  playback,
  onSettings,
  onGroup,
}: SpeakersProps): ReactElement {
  const { t } = useI18n();
  const { rooms, lead } = selected;
  const [menuFor, setMenuFor] = useState<string | null>(null);
  // Half of a pair that leads other speakers too may have lost its partner all the same.
  const sides = usePairSides(rooms);
  // Read from the rooms each time, so the sheet shows what the speaker does now.
  const menuRoom = rooms.find((r) => r.id === menuFor) ?? null;
  return (
    <>
      <SheetBody>
        <SetMenu title={t('speakersControl')}>
          <View role="radiogroup" aria-label={t('speakersControl')} style={sp.rows}>
            {rooms.map((room, i) => (
              <SpeakerRow
                key={room.id}
                room={room}
                paired={pairPartner(room, rooms, sides) !== null}
                first={i === 0}
                on={room.id === lead?.id}
                onSelect={() => {
                  selected.select(room.id);
                  close();
                }}
                onMore={() => setMenuFor(room.id)}
                onPair={() => {
                  close();
                  onSettings(room, 'stereo');
                }}
              />
            ))}
          </View>
        </SetMenu>
      </SheetBody>
      <SpeakerActions
        room={menuRoom}
        selected={menuRoom !== null && menuRoom.id === lead?.id}
        onClose={() => setMenuFor(null)}
        onSettings={(room) => {
          close();
          onSettings(room);
        }}
        onGroup={(room) => {
          // The group sheet is the selected speaker's: another one becomes it first.
          if (room.id !== lead?.id) selected.select(room.id);
          close();
          onGroup();
        }}
        onPower={(room, on) => {
          void playback.roomPower(room, on);
        }}
        onSource={(source) => {
          void playback.setSource(source);
        }}
      />
    </>
  );
}
