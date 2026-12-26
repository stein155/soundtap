// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { soon } from '../../../ui/later';
import type { ErrorPage as Page } from '.';

// The sheet for a failure that stopped what was asked loads just after the first page, not with
// it: such a failure is the speaker's answer to something asked from the page
// (loadErrorPage.native.ts: the app has it on board).
export const ErrorPage = soon<ComponentProps<typeof Page>>(async () =>
  import('.').then((m) => ({ default: m.ErrorPage }))
);
