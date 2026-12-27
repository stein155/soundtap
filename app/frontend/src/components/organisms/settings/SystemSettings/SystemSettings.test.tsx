// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, it, expect, vi } from 'vitest';
import { fireEvent, waitFor, within } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import * as api from '../../../../lib/api';
import { FactoryReset, SupportSettings } from '.';

vi.mock('../../../../lib/api', () => ({
  getSupportBundle: vi.fn(),
  factoryReset: vi.fn(),
  getChecks: vi.fn().mockResolvedValue([]),
  reboot: vi.fn(),
}));

// jsdom has no object URLs; a subclass keeps the rest of URL as it is.
function stubObjectURLs() {
  const createObjectURL = vi.fn().mockReturnValue('blob:support');
  vi.stubGlobal(
    'URL',
    class extends URL {
      public static override createObjectURL = createObjectURL;
      public static override revokeObjectURL = vi.fn();
    }
  );
  return createObjectURL;
}

describe('SystemSettings support bundle', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('saves the archive the speaker sends under its own name', async () => {
    const blob = new Blob(['zip'], { type: 'application/zip' });
    vi.mocked(api.getSupportBundle).mockResolvedValue({
      blob,
      name: 'soundtap-support-20261120-101500.zip',
    });
    const createObjectURL = stubObjectURLs();
    const saved: { href: string; download: string }[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function click(
      this: HTMLAnchorElement
    ) {
      saved.push({ href: this.href, download: this.download });
    });

    const { getByRole } = renderWithI18n(<SupportSettings speaker="kitchen" onOpen={vi.fn()} />);
    fireEvent.click(getByRole('button', { name: 'Download support bundle' }));

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(api.getSupportBundle).toHaveBeenCalledWith('kitchen');
    expect(createObjectURL).toHaveBeenCalledWith(blob);
    expect(saved[0]).toEqual({
      href: 'blob:support',
      download: 'soundtap-support-20261120-101500.zip',
    });
  });

  it('says why when nobody pressed a button on the speaker', async () => {
    vi.mocked(api.getSupportBundle).mockRejectedValue(
      Object.assign(new Error('press a button'), { status: 403, code: 'not_confirmed' })
    );
    const { getByRole, findByRole } = renderWithI18n(
      <SupportSettings speaker="" onOpen={vi.fn()} />
    );
    const button = getByRole('button', { name: 'Download support bundle' });
    fireEvent.click(button);

    const alert = await findByRole('alert');
    expect(alert.textContent).toContain('The support bundle couldn’t be downloaded.');
    expect(button.hasAttribute('disabled')).toBe(false);
  });

  // The speaker waits for a press before it sends anything: a screen reader must hear that
  // the download is still going.
  it('marks the button busy while the speaker waits for a press', async () => {
    vi.mocked(api.getSupportBundle).mockReturnValue(new Promise(vi.fn()));
    const { getByRole } = renderWithI18n(<SupportSettings speaker="" onOpen={vi.fn()} />);
    const button = getByRole('button', { name: 'Download support bundle' });
    fireEvent.click(button);
    await waitFor(() => expect(button.getAttribute('aria-busy')).toBe('true'));
  });
});

describe('SystemSettings support bundle on an iPhone', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  // The speaker's page is on http, without the share sheet, and iOS saves from a link only
  // when the owner taps it: Save is that link.
  it("offers Save as a link to the zip on the speaker's own page", async () => {
    const blob = new Blob(['zip'], { type: 'application/zip' });
    vi.mocked(api.getSupportBundle).mockResolvedValue({ blob, name: 'soundtap-support.zip' });
    stubObjectURLs();
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click');
    vi.stubGlobal('navigator', {
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X)',
      maxTouchPoints: 5,
    });

    const { getByRole, findByRole } = renderWithI18n(
      <SupportSettings speaker="" onOpen={vi.fn()} />
    );
    fireEvent.click(getByRole('button', { name: 'Download support bundle' }));
    const save = await findByRole('link', { name: 'Save' });

    expect(save.getAttribute('href')).toBe('blob:support');
    expect(save.getAttribute('download')).toBe('soundtap-support.zip');
    expect(save.hasAttribute('target')).toBe(false);
    expect(click).not.toHaveBeenCalled();
  });

  // On https the page has the share sheet, which opens only within a press, and the wait for
  // the speaker's button outlasts the first one: a Save button then shares the zip.
  it('offers Save when the press has expired by the time the zip comes', async () => {
    vi.mocked(api.getSupportBundle).mockResolvedValue({
      blob: new Blob(['zip'], { type: 'application/zip' }),
      name: 'soundtap-support.zip',
    });
    const share = vi
      .fn<(data: ShareData) => Promise<void>>()
      .mockRejectedValueOnce(new DOMException('no gesture', 'NotAllowedError'))
      .mockResolvedValue();
    vi.stubGlobal('navigator', {
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X)',
      maxTouchPoints: 5,
      canShare: () => true,
      share,
    });

    const { getByRole, findByRole } = renderWithI18n(
      <SupportSettings speaker="" onOpen={vi.fn()} />
    );
    fireEvent.click(getByRole('button', { name: 'Download support bundle' }));
    fireEvent.click(await findByRole('button', { name: 'Save' }));

    expect(share).toHaveBeenCalledTimes(2);
    const { files } = share.mock.calls[1]?.[0] ?? {};
    expect(files?.[0]?.name).toBe('soundtap-support.zip');
  });
});

describe('SystemSettings factory reset', () => {
  it('says why the speaker did not erase', async () => {
    vi.mocked(api.factoryReset).mockRejectedValue(
      Object.assign(new Error('press a button'), { status: 403, code: 'not_confirmed' })
    );
    const { getByRole, findByRole, findByText } = renderWithI18n(<FactoryReset speaker="" />);
    fireEvent.click(getByRole('button', { name: 'Clear presets and settings' }));
    const sheet = await findByRole('dialog', { name: 'Erase this speaker?' });
    fireEvent.click(within(sheet).getByRole('button', { name: 'Clear presets and settings' }));
    expect(
      await findByText(
        'Reset failed. Nothing was erased. (nobody held a button on the speaker in time)'
      )
    ).toBeTruthy();
  });
});
