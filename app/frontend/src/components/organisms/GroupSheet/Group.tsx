// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text, View } from 'react-native';
import { SetMenu } from '../../molecules/SetMenu';
import { VolumeSlider } from '../../molecules/VolumeSlider';
import { useI18n } from '../../../lib/i18n';
import type { Room } from '../../../hooks/useRooms';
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
  // Who can join: online, and not following another leader.
  const free = rooms.filter(
    (r) => r.id !== lead.id && r.online && (!r.linkedTo || r.linkedTo === lead.id)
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
            volume={r.volume}
            member={r.linkedTo === lead.id}
            onToggle={() => {
              void (r.linkedTo === lead.id ? grouping.unlink(r) : grouping.link(r));
            }}
            onVolume={(v) => volume.setRoomVolume(r, v)}
          />
        ))}
      </SetMenu>
      <Others lead={lead} />
      <GroupActions grouping={grouping} joinable={joinable} joined={joined} />
    </SheetBody>
  );
}
