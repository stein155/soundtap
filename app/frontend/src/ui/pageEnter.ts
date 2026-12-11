// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext } from 'react';

// A main page coming in where the start page or another page was (AppShell): its Sheet fades
// its body in under a bar that stays put. The whole page used to fade, its bar with it, so
// the menu and the presets went for a frame and came back, though both pages have them in
// the same place. A page inside the page (a layer's own) does not fade again.
export const PageEnter = createContext(false);

export const usePageEnter = (): boolean => useContext(PageEnter);
