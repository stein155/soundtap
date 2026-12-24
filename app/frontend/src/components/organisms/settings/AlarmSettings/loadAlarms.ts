// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { later } from '../../../../ui/later';

// The alarms load when first opened, not with the settings (loadAlarms.native.ts: the app has
// them on board, and waits for nothing).
export const Alarms = later(async () => import('.').then((m) => ({ default: m.Alarms })));
