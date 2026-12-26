// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { later } from '../../ui/later';
import type { SourcePage as Page } from './SourcePage';

// The search and the whole recent list load when first opened, not with the home page
// (loadSourcePage.native.ts: the app has them on board, and waits for nothing). When the script
// does not come (a tab left open while the speaker was updated, or the phone off its Wi-Fi) the
// page says so in its own place, and the rest of the screen stays.
export const SourcePage = later<ComponentProps<typeof Page>>(async () =>
  import('./SourcePage').then((m) => ({ default: m.SourcePage }))
);
