// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext } from 'react';

// The colour of the keyboard's focus ring for the buttons inside: over a picture it has to
// be light, whatever the theme. Unset, the ring takes the ink.
export const RingColour = createContext<string | undefined>(undefined);

export const useRingColour = (): string | undefined => useContext(RingColour);
