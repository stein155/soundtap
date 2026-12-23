// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Where the app keeps the speaker it reaches the others through (shell/Gateway.native.tsx).
export const GATEWAY_PREF = 'soundtap.gateway';

// Pins a development build to the demo server.
export const pinned = process.env['EXPO_PUBLIC_SOUNDTAP_GATEWAY'];
