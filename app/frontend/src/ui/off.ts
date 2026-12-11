// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext } from 'react';

// Controls inside a part of a form that is switched off (the MQTT broker fields while the
// bridge is off): out of reach, as in a disabled <fieldset>.
export const Off = createContext(false);

export function useOff(): boolean {
  return useContext(Off);
}
