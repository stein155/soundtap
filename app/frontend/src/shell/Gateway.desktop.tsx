// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode } from 'react';
import { setGateway } from '../lib/origin';

// The desktop app's way in, for now: the gateway VITE_SOUNDTAP_GATEWAY names (the demo
// server in development). Finding speakers on the network comes with mDNS from Rust.
const env: Partial<Record<string, string>> = import.meta.env;
const pinned = env['VITE_SOUNDTAP_GATEWAY'] ?? '';
if (pinned) setGateway(pinned);

const UNSET = 'Set VITE_SOUNDTAP_GATEWAY to a speaker address.';

export function Gateway({ children }: { readonly children: ReactNode }): ReactNode {
  return pinned ? children : <p>{UNSET}</p>;
}
