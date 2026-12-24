// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy } from 'react';

// Add speaker brings the install wizard's words in every language: it loads when first opened,
// not with settings and the search (loadAddSpeaker.native.ts: the app has it on board).
export const AddSpeaker = lazy(async () =>
  import('../../components/organisms/AddSpeaker').then((m) => ({ default: m.AddSpeaker }))
);
