// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, type ReactElement } from 'react';
import { SideNav } from '../../components/organisms/DrawerMenu/SideNav';
import { useNav } from '../../ui/useNav';
import { navTargets } from './navTargets';
import type { Layers } from './useLayers';

// The menu beside the page, where the window has room for it; a phone's goes in the drawer.
// A drawer left open closes once the window has room for the menu beside the page, so it
// does not come back when the window narrows again.
export function useSideNav(layers: Layers): ReactElement | null {
  const mode = useNav();
  const { open, hide } = layers;
  const strayDrawer = mode !== 'drawer' && open.drawer;
  useEffect(() => {
    if (strayDrawer) hide('drawer');
  }, [strayDrawer, hide]);
  return mode === 'drawer' ? null : <SideNav mode={mode} {...navTargets(layers)} />;
}
