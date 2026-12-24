// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { soon } from '../../../ui/later';
import type { GroupProps } from './Group';

// The group loads just after the first page, not with it (loadGroup.native.ts: the app has it
// on board).
export const Group = soon<GroupProps>(async () =>
  import('./Group').then((m) => ({ default: m.Group }))
);
