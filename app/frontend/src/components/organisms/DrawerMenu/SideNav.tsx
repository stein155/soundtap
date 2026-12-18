// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { useI18n } from '../../../lib/i18n';
import { dragRegion, windowButtons } from '../../../shell/chrome';
import { color, safeTop } from '../../../ui/tokens';
import { NAV_WIDTH, type FixedNav } from '../../../ui/useNav';
import { NavList, type NavTargets } from './NavList';

const s = StyleSheet.create({
  side: {
    zIndex: 1,
    flexShrink: 0,
    flexDirection: 'column',
    backgroundColor: color.surface,
    borderRightWidth: 1,
    borderRightColor: color.surface3,
  },
  // As tall as the top bar beside it: in the rail it carries that bar on over the rail, and
  // on macOS the window's buttons sit in it (tauri.macos.conf.json).
  top: { flexShrink: 0, height: safeTop(56), backgroundColor: color.surface },
  topRail: { marginRight: -1 },
  list: { paddingVertical: 8 },
  // Without the strip above, the first row keeps clear of a tablet's status bar.
  listTop: { paddingTop: safeTop(8) },
});

// The menu beside the page where the window has room for it (ui/useNav.ts): open for good
// as a sidebar, or as a rail of icons. The same rows as the drawer's (NavList).
export function SideNav({
  mode,
  ...targets
}: NavTargets & { readonly mode: FixedNav }): ReactElement {
  const { t } = useI18n();
  const rail = mode === 'rail';
  const strip = rail || windowButtons === 'mac';
  return (
    <View role="navigation" aria-label={t('menu')} style={[s.side, { width: NAV_WIDTH[mode] }]}>
      {strip && <View {...dragRegion} style={[s.top, rail && s.topRail]} />}
      <View style={[s.list, !strip && s.listTop]}>
        <NavList {...targets} variant={mode} />
      </View>
    </View>
  );
}
