// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type ReactElement } from 'react';
import { View } from 'react-native';
import { SheetModal } from '../../molecules/SheetModal';
import { exitDuration } from '../../molecules/SheetModal/exit';
import { useI18n } from '../../../lib/i18n';
import { m } from './look';
import { NavList, type NavTargets } from './NavList';

export type { DrawerPage, NavTargets } from './NavList';

interface Props extends NavTargets {
  readonly open: boolean;
  readonly onClose: () => void;
}

// The menu from the left: where else the app goes. Each row closes the menu, then goes; the
// home page is Just for You, so that row only goes back to it. A source's icon is grey
// until its row is the active one.
export function DrawerMenu({ open, onClose, ...targets }: Props): ReactElement {
  const { t } = useI18n();
  // The drawer leaves first: a page swapped in under it, or a settings page opened over it,
  // cut across its slide. Only the latest pick goes: reopening the menu, or another row,
  // drops one still waiting.
  const pending = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => {
    if (open) clearTimeout(pending.current);
  }, [open]);
  useEffect(() => () => clearTimeout(pending.current), []);
  const go = (action: () => void) => {
    onClose();
    clearTimeout(pending.current);
    // As long as the drawer's exit (--dur-exit), and no wait with less motion.
    pending.current = setTimeout(action, exitDuration());
  };
  return (
    <SheetModal open={open} onClose={onClose} label={t('menu')} variant="drawer">
      <View role="navigation" style={m.menu}>
        <NavList {...targets} pick={go} />
      </View>
    </SheetModal>
  );
}
