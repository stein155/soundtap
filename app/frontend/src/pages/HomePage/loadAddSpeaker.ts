// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { later } from '../../ui/later';
import type { AddSpeaker as Wizard } from '../../components/organisms/AddSpeaker';

// Add speaker brings the install wizard's words in every language: it loads when first opened,
// not with settings and the search (loadAddSpeaker.native.ts: the app has it on board). A script
// that does not come says so in its place (ui/later.tsx).
export const AddSpeaker = later<ComponentProps<typeof Wizard>>(async () =>
  import('../../components/organisms/AddSpeaker').then((m) => ({ default: m.AddSpeaker }))
);
