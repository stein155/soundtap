// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect } from 'react';

// Where the app keeps the speaker it reaches the others through (shell/Gateway.native.tsx).
export const GATEWAY_PREF = 'soundtap.gateway';

// Pins a development build to the demo server.
export const pinned = process.env['EXPO_PUBLIC_SOUNDTAP_GATEWAY'];

// An install wizard open in the app holds the gateway where it is: on its way the phone joins
// the speaker's own network, and a search started for that would close the wizard and leave
// the install it follows. Once the wizard closes, the next check finds the move.
let holds = 0;
export const gatewayHeld = (): boolean => holds > 0;
export function useGatewayHold(): void {
  useEffect(() => {
    holds += 1;
    return () => {
      holds -= 1;
    };
  }, []);
}
