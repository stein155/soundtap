// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { SideNav } from '../../components/organisms/DrawerMenu/SideNav';
import { useNav } from '../../ui/useNav';
import { navTargets } from './navTargets';
import type { Layers } from './useLayers';

// The menu beside the page, where the window has room for it; a phone's goes in the drawer.
export function useSideNav(layers: Layers): ReactElement | null {
  const mode = useNav();
  return mode === 'drawer' ? null : <SideNav mode={mode} {...navTargets(layers)} />;
}
