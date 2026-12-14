// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { StockSpeaker } from '../../../lib/install/stock';

// Which speaker the app's own install is for: a found one, or one in setup mode.
export type AppTarget = { ip: string; speaker: StockSpeaker | null } | 'unseen';
