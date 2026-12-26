// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text, View } from 'react-native';
import { SetMenu } from '../../molecules/SetMenu';
import { VolumeSlider } from '../../molecules/VolumeSlider';
import { useI18n } from '../../../lib/i18n';
import type { Room } from '../../../hooks/useRooms';
import { pairPartner, usePairSides } from '../../../hooks/stereoPair';
import type { useGrouping } from '../../../hooks/useGrouping';
import type { useRoomVolume } from '../../../hooks/useRoomVolume';
import { Tap } from '../../../ui/Tap';
import { sp } from '../SpeakersSheet/look';
import { Disc, SheetBody } from '../SpeakersSheet/parts';
import { Member } from './Member';
import { Others } from './Others';

export interface GroupProps {
  readonly rooms: Room[];
  // The selected speaker, whose group it is.
  readonly lead: Room;
  readonly grouping: ReturnType<typeof useGrouping>;
  readonly volume: ReturnType<typeof useRoomVolume>;
}

const average = (rooms: Room[]) =>
  Math.round(rooms.reduce((sum, r) => sum + r.volume, 0) / rooms.length);

// One button for all of them: join every free speaker, or end the group.
function GroupActions({
  grouping,
  joinable,
  joined,
}: {
  readonly grouping: GroupProps['grouping'];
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

// The volume of the whole group, each speaker that can join as a switch with its own volume
// once it plays along, and one button for all of them or to end the group.
export function Group({ rooms, lead, grouping, volume }: GroupProps): ReactElement {
  const { t } = useI18n();
  // A stereo pair is one speaker. Its second speaker plays along with the first for good: it
  // has its own volume here, but is neither switched off nor let go with the others. Half of
  // another pair cannot join: its first speaker would let its partner go first. A grouped
  // speaker that has not said which channel it plays counts as half of a pair until it has.
  const sides = usePairSides(rooms);
  const partner = pairPartner(lead, rooms, sides);
  // Who can join: online, and not following another leader.
  const free = rooms.filter(
    (r) =>
      r.id !== lead.id &&
      r.online &&
      (!r.linkedTo || r.linkedTo === lead.id) &&
      (r.id === partner?.id || !pairPartner(r, rooms, sides))
  );
  const joined = free.filter((r) => r.linkedTo === lead.id);
  const joinable = free.filter((r) => r.linkedTo !== lead.id);
  return (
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
            picture={<Disc model={r.model} small />}
            name={r.name}
            note={r.id === partner?.id && sides.get(r.id) === true ? t('stereoPair') : undefined}
            volume={r.volume}
            member={r.linkedTo === lead.id}
            onToggle={
              r.id === partner?.id
                ? undefined
                : () => {
                    void (r.linkedTo === lead.id ? grouping.unlink(r) : grouping.link(r));
                  }
            }
            onVolume={(v) => volume.setRoomVolume(r, v)}
          />
        ))}
      </SetMenu>
      <Others lead={lead} />
      <GroupActions
        grouping={grouping}
        joinable={joinable}
        joined={joined.filter((r) => r.id !== partner?.id)}
      />
    </SheetBody>
  );
}
