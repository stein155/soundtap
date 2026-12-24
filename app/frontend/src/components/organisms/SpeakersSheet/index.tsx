// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, type ReactElement } from 'react';
import { SheetHead } from '../../molecules/SheetHead';
import { SheetLoading } from '../../molecules/SheetLoading';
import { SheetModal } from '../../molecules/SheetModal';
import { useI18n } from '../../../lib/i18n';
import { Speakers } from './loadSpeakers';
import type { SpeakersProps } from './Speakers';

interface Props extends Omit<SpeakersProps, 'close'> {
  readonly open: boolean;
  readonly onClose: () => void;
}

// Which speaker this page controls, as the design's "Speaker wisselen".
export function SpeakersSheet({ open, onClose, ...props }: Props): ReactElement {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onClose} label={t('speakers')} frame="speakers">
      {(close) => (
        <>
          <SheetHead title={t('speakers')} onClose={close} />
          <Suspense fallback={<SheetLoading />}>
            <Speakers {...props} close={close} />
          </Suspense>
        </>
      )}
    </SheetModal>
  );
}
