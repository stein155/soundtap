// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The desktop app has no page origin either: it reaches its gateway speaker as the phone
// app does (origin.native.ts).
export { absolute, gatewayIs, setGateway } from './origin.native';
