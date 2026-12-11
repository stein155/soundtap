// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { View } from 'react-native';
import { ChoiceList } from '../../molecules/ChoiceList';
import { SetItem } from '../../molecules/SetItem';
import { SetMenu } from '../../molecules/SetMenu';
import { SheetHead } from '../../molecules/SheetHead';
import { SheetModal } from '../../molecules/SheetModal';
import { useI18n } from '../../../lib/i18n';
import { sourceOf, sourcesOf, type Source } from '../../../lib/rooms';
import type { Room } from '../../../hooks/useRooms';
import { useRoomUpdate } from '../../../hooks/updates';
import { sp } from './look';

interface Props {
  // The speaker the sheet is for; null closes it.
  readonly room: Room | null;
  // Whether it is the speaker this page controls: only that one picks its source here.
  readonly selected: boolean;
  readonly onClose: () => void;
  readonly onSettings: (room: Room) => void;
  readonly onGroup: (room: Room) => void;
  readonly onPower: (room: Room, on: boolean) => void;
  readonly onSource: (source: Source) => void;
}

// The source of the selected speaker, when it has more than one: a row that folds the
// choice open under it.
function SourceRow({
  room,
  onSource,
}: {
  readonly room: Room;
  readonly onSource: (source: Source) => void;
}): ReactElement | null {
  const { t } = useI18n();
  const [choosing, setChoosing] = useState(false);
  const sources = sourcesOf(room.sources);
  const current = sourceOf(room.now);
  if (sources.length < 2) return null;
  return (
    <>
      <SetItem
        icon="wifi"
        label={t('source')}
        meta={t(`src_${current}`)}
        expanded={choosing}
        onPress={() => setChoosing((c) => !c)}
      />
      {choosing && (
        <View style={sp.choice}>
          <ChoiceList<Source>
            label={t('source')}
            value={current}
            options={sources.map((s) => ({ value: s, label: t(`src_${s}`) }))}
            onChange={onSource}
          />
        </View>
      )}
    </>
  );
}

// What else can be done with one speaker, from the ··· on its row, in a sheet from the
// bottom under its name: its settings, its group, and its power. The selected speaker also
// picks its source here.
export function SpeakerActions({
  room,
  selected,
  onClose,
  onSettings,
  onGroup,
  onPower,
  onSource,
}: Props): ReactElement {
  const { t } = useI18n();
  // The speaker stays drawn while the sheet slides away.
  const [shown, setShown] = useState(room);
  if (room && room !== shown) setShown(room);
  // Power waits while the speaker updates.
  const updating = useRoomUpdate(shown) !== null;
  const on = !!shown?.now && !shown.now.standby;
  return (
    <SheetModal open={!!room} onClose={onClose} label={shown?.name ?? ''} frame="actions">
      {(close) =>
        shown && (
          <>
            <SheetHead title={shown.name} onClose={close} />
            <View style={sp.menu}>
              <SetMenu>
                <SetItem
                  icon="settings"
                  label={t('settings')}
                  onPress={() => {
                    close();
                    onSettings(shown);
                  }}
                />
                {selected && (
                  <SourceRow
                    room={shown}
                    onSource={(source) => {
                      close();
                      onSource(source);
                    }}
                  />
                )}
                <SetItem
                  icon="group"
                  label={t('group')}
                  onPress={() => {
                    close();
                    onGroup(shown);
                  }}
                />
                <SetItem
                  icon="power"
                  acts
                  disabled={updating}
                  label={t(on ? 'speakerOff' : 'speakerOn')}
                  desc={on ? t('speakerOffSub') : undefined}
                  onPress={() => {
                    close();
                    onPower(shown, !on);
                  }}
                />
              </SetMenu>
            </View>
          </>
        )
      }
    </SheetModal>
  );
}
