// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, useState, type ReactElement } from 'react';
import { View } from 'react-native';
import { SetItem } from '../../molecules/SetItem';
import { SetMenu } from '../../molecules/SetMenu';
import { SheetHead } from '../../molecules/SheetHead';
import { SheetLoading } from '../../molecules/SheetLoading';
import { SheetModal } from '../../molecules/SheetModal';
import type { Room } from '../../../hooks/useRooms';
import { useI18n } from '../../../lib/i18n';
import { copyable } from '../../../lib/presets';
import type { Preset } from '../../../lib/types';
import { CopySheet } from './loadCopySheet';
import { p } from './look';

// Under the presets, in a household of more than one speaker: these presets on another
// speaker too. The favorite and the alarms stay each speaker's own.
export function CopyPresets({
  presets,
  rooms,
}: {
  readonly presets: (Preset | null)[];
  // The other speakers.
  readonly rooms: readonly Room[];
}): ReactElement | null {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  if (rooms.length === 0 || copyable(presets).can.length === 0) return null;
  return (
    <>
      <View style={p.copy}>
        <SetMenu>
          <SetItem icon="copy" label={t('copyPresets')} onPress={() => setOpen(true)} />
        </SetMenu>
      </View>
      <SheetModal
        open={open}
        onClose={() => setOpen(false)}
        label={t('copyPresetsTitle')}
        frame="speakers"
      >
        {(close) => (
          <Suspense
            fallback={
              <>
                <SheetHead title={t('copyPresetsTitle')} onClose={close} />
                <SheetLoading />
              </>
            }
          >
            <CopySheet presets={presets} rooms={rooms} close={close} />
          </Suspense>
        )}
      </SheetModal>
    </>
  );
}
