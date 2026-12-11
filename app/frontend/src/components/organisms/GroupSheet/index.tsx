// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text, View } from 'react-native';
import { SetMenu } from '../../molecules/SetMenu';
import { SheetHead } from '../../molecules/SheetHead';
import { SheetModal } from '../../molecules/SheetModal';
import { VolumeSlider } from '../../molecules/VolumeSlider';
import { useI18n } from '../../../lib/i18n';
import type { Room } from '../../../hooks/useRooms';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import type { useGrouping } from '../../../hooks/useGrouping';
import type { useRoomVolume } from '../../../hooks/useRoomVolume';
import { Tap } from '../../../ui/Tap';
import { sp } from '../SpeakersSheet/look';
import { Disc, SheetBody } from '../SpeakersSheet/parts';

interface Props {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly selected: SelectedRoom;
  readonly grouping: ReturnType<typeof useGrouping>;
  readonly volume: ReturnType<typeof useRoomVolume>;
}

const average = (rooms: Room[]) =>
  Math.round(rooms.reduce((sum, r) => sum + r.volume, 0) / rooms.length);

// One speaker that can play along: its drawing, its name and a switch; once it plays
// along, its own volume under it.
function Member({
  room,
  member,
  first,
  onToggle,
  onVolume,
}: {
  readonly room: Room;
  readonly member: boolean;
  readonly first: boolean;
  readonly onToggle: () => void;
  readonly onVolume: (v: number) => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <View style={[sp.member, !first && sp.between]}>
      <Tap role="switch" checked={member} onPress={onToggle} style={[sp.row, sp.memberRow]}>
        <Disc model={room.model} small />
        <Text style={sp.memberName}>{room.name}</Text>
        <View aria-hidden style={[sp.switch, member && sp.switchOn]}>
          <View style={[sp.knob, member && sp.knobOn]} />
        </View>
      </Tap>
      {member && (
        <View style={sp.vol}>
          <VolumeSlider
            look="member"
            label={`${room.name} ${t('volume')}`}
            value={room.volume}
            onChange={onVolume}
            showValue
          />
        </View>
      )}
    </View>
  );
}

// One button for all of them: join every free speaker, or end the group.
function GroupActions({
  grouping,
  joinable,
  joined,
}: {
  readonly grouping: Props['grouping'];
  readonly joinable: Room[];
  readonly joined: Room[];
}): ReactElement {
  const { t } = useI18n();
  return (
    <View style={sp.actions}>
      {joinable.length > 0 ? (
        <Tap
          onPress={() => {
            void grouping.linkMany(joinable);
          }}
          style={sp.primary}
        >
          <Text style={sp.primaryText}>{t('playOnAll')}</Text>
        </Tap>
      ) : (
        joined.length > 0 && (
          <Tap
            onPress={() => {
              void grouping.unlinkMany(joined);
            }}
            style={sp.power}
          >
            <Text style={sp.powerText}>{t('stopPlayOnAll')}</Text>
          </Tap>
        )
      )}
    </View>
  );
}

// Who plays along with the selected speaker, as the design's "Groep" (from now playing's
// Group): the volume of the whole group, each speaker that can join as a switch with its
// own volume once it plays along, and one button for all of them or to end the group.
export function GroupSheet({
  open,
  onClose,
  selected,
  grouping,
  volume,
}: Props): ReactElement | null {
  const { t } = useI18n();
  const { rooms, lead } = selected;
  if (!lead) return null;
  // Who can join: online, and not following another leader.
  const free = rooms.filter(
    (r) => r.id !== lead.id && r.online && (!r.linkedTo || r.linkedTo === lead.id)
  );
  const joined = free.filter((r) => r.linkedTo === lead.id);
  const joinable = free.filter((r) => r.linkedTo !== lead.id);
  return (
    <SheetModal open={open} onClose={onClose} label={t('group')} frame="speakers">
      {(close) => (
        <>
          <SheetHead title={t('group')} onClose={close} />
          <SheetBody>
            {joined.length > 0 && (
              <SetMenu title={t('grpVolume')}>
                <View style={[sp.vol, sp.allVol]}>
                  <VolumeSlider
                    look="all"
                    label={t('grpVolume')}
                    value={average([lead, ...joined])}
                    onChange={volume.setGroupVolume}
                    showValue
                  />
                </View>
              </SetMenu>
            )}
            <SetMenu title={t('playTogetherWith', { name: lead.name })}>
              {free.map((r, i) => (
                <Member
                  key={r.id}
                  first={i === 0}
                  room={r}
                  member={r.linkedTo === lead.id}
                  onToggle={() => {
                    void (r.linkedTo === lead.id ? grouping.unlink(r) : grouping.link(r));
                  }}
                  onVolume={(v) => volume.setRoomVolume(r, v)}
                />
              ))}
            </SetMenu>
            <GroupActions grouping={grouping} joinable={joinable} joined={joined} />
          </SheetBody>
        </>
      )}
    </SheetModal>
  );
}
