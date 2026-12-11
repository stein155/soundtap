// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The phone app's bundler (Expo's Metro). It takes a component's `.native.tsx` before its
// `.tsx` where the app needs different code (ADR 0141); the web UI is built by Vite.
const { getDefaultConfig } = require('expo/metro-config');

module.exports = getDefaultConfig(__dirname);
