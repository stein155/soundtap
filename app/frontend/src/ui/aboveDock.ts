// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext } from 'react';

// A page that ends at the docked player and speaker bars (AppShell): the dock under it keeps
// clear of the phone's home indicator, so the page's own foot (Sheet's bottom padding, a
// Save bar) does not keep clear of it a second time. A layer over the page sets it back.
export const AboveDock = createContext(false);

export const useAboveDock = (): boolean => useContext(AboveDock);
