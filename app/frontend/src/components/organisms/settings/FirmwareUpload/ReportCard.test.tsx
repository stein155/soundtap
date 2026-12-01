// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { renderWithI18n } from '../../../../test/render';
import { loadLanguage, makeT } from '../../../../lib/i18n';
import en from '../../../../lib/i18n/messages/en';
import type { FirmwareReport } from '../../../../lib/types';
import { ReportCard } from './ReportCard';

const report = (confirm?: NonNullable<FirmwareReport['confirm']>): FirmwareReport => {
  const base: FirmwareReport = {
    size: 1,
    modules: [],
    kernel: 'mainline',
    models: ['st10'],
    installable: true,
  };
  return confirm === undefined ? base : { ...base, confirm };
};

const noop = vi.fn().mockResolvedValue(undefined);

// ADR 0048: an unsigned build installs on the press alone, and the page says so before it
// asks; a signed package and Bose's own file, which has its own warning, do not get it.
describe('ReportCard', () => {
  it('tells an unsigned build that the press on the speaker installs it', () => {
    const { queryByText } = renderWithI18n(
      <ReportCard
        report={report('install')}
        signed={false}
        busy={false}
        onInstall={noop}
        onReboot={noop}
      />
    );
    expect(queryByText(en.firmwareUnsigned)).not.toBeNull();
  });

  it('says nothing of the kind for a signed package or Bose firmware', () => {
    for (const [r, signed] of [
      [report('install'), true],
      [report('stock'), false],
    ] as const) {
      const { queryByText, unmount } = renderWithI18n(
        <ReportCard report={r} signed={signed} busy={false} onInstall={noop} onReboot={noop} />
      );
      expect(queryByText(en.firmwareUnsigned)).toBeNull();
      unmount();
    }
  });
});

// The speaker's reason is English; its code is said in the page's language.
describe('ReportCard after an install', () => {
  const installed: FirmwareReport = {
    ...report(),
    installed: true,
    slot: 'Pong',
    runningSlot: 'Ping',
    reason: 'Installed into Pong and selected it.',
    reasonCode: 'installed',
  };

  it('says the result in the language of the page', async () => {
    await loadLanguage('nl');
    const { queryByText } = renderWithI18n(
      <ReportCard report={installed} busy={false} onInstall={noop} onReboot={noop} />,
      { lang: 'nl' }
    );
    expect(
      queryByText(makeT('nl')('firmwareResultInstalled', { slot: 'Pong', running: 'Ping' }))
    ).not.toBeNull();
    expect(queryByText('Installed into Pong and selected it.')).toBeNull();
  });

  it("keeps the speaker's error after the translated text of an unsaved recovery state", async () => {
    await loadLanguage('nl');
    const unsaved = {
      ...installed,
      reasonCode: 'installed_unsaved' as const,
      reasonDetail: 'disk full',
    };
    const { queryByText } = renderWithI18n(
      <ReportCard report={unsaved} busy={false} onInstall={noop} onReboot={noop} />,
      { lang: 'nl' }
    );
    const text = makeT('nl')('firmwareResultUnsaved', { slot: 'Pong', running: 'Ping' });
    expect(queryByText(`${text} (disk full)`)).not.toBeNull();
  });

  it("keeps the speaker's words for a code it does not know", () => {
    // @ts-expect-error a newer speaker may send a code this build does not list
    const newer: typeof installed = { ...installed, reasonCode: 'installed_somehow' };
    const { queryByText } = renderWithI18n(
      <ReportCard report={newer} busy={false} onInstall={noop} onReboot={noop} />
    );
    expect(queryByText('Installed into Pong and selected it.')).not.toBeNull();
  });
});
