// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The phone app's bundler (Expo's Metro). It takes a component's `.native.tsx` before its
// `.tsx` where the app needs different code (ADR 0141); the web UI is built by Vite.
const { withVoltra } = require('@use-voltra/metro');
const { getDefaultConfig } = require('expo/metro-config');

// Voltra bundles each widget of the iPhone apart, for the engine iOS draws it in
// (widget-config.js).
module.exports = withVoltra(getDefaultConfig(__dirname));
