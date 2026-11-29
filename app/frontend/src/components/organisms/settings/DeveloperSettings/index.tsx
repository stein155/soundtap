// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Stack } from '../../../atoms/Stack';
import { CrashReportSwitch } from '../CrashReport';
import { PairedApps } from '../PairedApps';

// What only someone working on SoundTap needs, kept off the speaker's page: offering crash
// reports (ADR 0126) and the API clients paired with a press. Installing a file by hand, an own build among them, and the way back
// to Bose live under Updates.
export function DeveloperSettings({
  speaker,
  crashReports,
  onCrashReports,
}: {
  readonly speaker: string;
  readonly crashReports: boolean;
  readonly onCrashReports: (on: boolean) => void;
}): ReactElement {
  return (
    <Stack gap={8}>
      <CrashReportSwitch speaker={speaker} on={crashReports} onChange={onCrashReports} />
      <PairedApps speaker={speaker} />
    </Stack>
  );
}
