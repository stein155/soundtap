// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { soon } from '../../../ui/later';
import type { DrawerMenu as Menu } from '.';

// The phone's menu drawer loads just after the first page, not with it: it starts closed, and a
// wide window shows the menu beside the page instead (SideNav, which stays in the first page).
// loadDrawerMenu.native.ts: the app has it on board.
export const DrawerMenu = soon<ComponentProps<typeof Menu>>(async () =>
  import('.').then((m) => ({ default: m.DrawerMenu }))
);
