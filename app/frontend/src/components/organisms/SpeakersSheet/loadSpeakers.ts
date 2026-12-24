// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { soon } from '../../../ui/later';
import type { SpeakersProps } from './Speakers';

// The speakers load just after the first page, not with it (loadSpeakers.native.ts: the app has
// them on board).
export const Speakers = soon<SpeakersProps>(async () =>
  import('./Speakers').then((m) => ({ default: m.Speakers }))
);
