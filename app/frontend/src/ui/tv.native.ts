// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Platform } from 'react-native';

// Android TV and Google TV: a remote has a D-pad and no touch, so what a touch screen does
// by dragging or holding gets a button that focus can reach.
export const isTV = (): boolean => Platform.isTV;
