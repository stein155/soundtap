// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, type ReactElement } from 'react';
import { SheetHead } from '../../molecules/SheetHead';
import { SheetLoading } from '../../molecules/SheetLoading';
import { SheetModal } from '../../molecules/SheetModal';
import { useI18n } from '../../../lib/i18n';
import { Presets } from './loadPresets';
import type { PresetsProps } from './Presets';

interface Props extends Omit<PresetsProps, 'close'> {
  readonly open: boolean;
  readonly onClose: () => void;
}

// The selected room's six presets and its favorite, in a sheet from the bottom.
export function PresetsSheet({ open, onClose, ...props }: Props): ReactElement {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onClose} label={t('presetsAndFavorites')} frame="presets">
      {(close) => (
        <Suspense
          fallback={
            <>
              <SheetHead title={t('presetsAndFavorites')} onClose={close} />
              <SheetLoading />
            </>
          }
        >
          <Presets {...props} close={close} />
        </Suspense>
      )}
    </SheetModal>
  );
}
