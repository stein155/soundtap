// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeAll, describe, expect, it } from 'vitest';
import { loadLanguage, makeT, type TranslateFn } from './i18n';
import { bluetoothSummary } from './summaries';

let t: TranslateFn;
beforeAll(async () => {
  await loadLanguage('nl');
  t = makeT('nl');
});

describe('bluetoothSummary', () => {
  const status = { adapter: true, alias: 'Keuken', powered: true, discoverable: false };

  it('names the paired devices', () => {
    const devices = [{ address: '02:00:00:00:00:01', name: 'Telefoon', connected: false }];
    expect(bluetoothSummary({ ...status, devices }, t)).toBe('Telefoon');
  });

  // A speaker with nothing paired sent "devices": null, and the settings page failed on it.
  it('says nothing is paired when the list is null or empty', () => {
    expect(bluetoothSummary({ ...status, devices: null }, t)).toBe(t('btNone'));
    expect(bluetoothSummary({ ...status, devices: [] }, t)).toBe(t('btNone'));
  });
});
