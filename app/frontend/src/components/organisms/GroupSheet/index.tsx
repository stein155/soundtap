// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, type ReactElement } from 'react';
import { SheetHead } from '../../molecules/SheetHead';
import { SheetLoading } from '../../molecules/SheetLoading';
import { SheetModal } from '../../molecules/SheetModal';
import { useI18n } from '../../../lib/i18n';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import type { GroupProps } from './Group';
import { Group } from './loadGroup';

interface Props extends Pick<GroupProps, 'grouping' | 'volume'> {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly selected: SelectedRoom;
}

// Who plays along with the selected speaker, as the design's "Groep" (from now playing's
// Group).
export function GroupSheet({
  open,
  onClose,
  selected: { rooms, lead },
  grouping,
  volume,
}: Props): ReactElement | null {
  const { t } = useI18n();
  if (!lead) return null;
  return (
    <SheetModal open={open} onClose={onClose} label={t('group')} frame="speakers">
      {(close) => (
        <>
          <SheetHead title={t('group')} onClose={close} />
          <Suspense fallback={<SheetLoading />}>
            <Group rooms={rooms} lead={lead} grouping={grouping} volume={volume} />
          </Suspense>
        </>
      )}
    </SheetModal>
  );
}
