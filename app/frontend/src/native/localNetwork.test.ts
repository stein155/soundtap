// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { LANGS } from '../lib/i18n';
import texts from './localNetwork.json';

describe('the reason iOS gives when it asks for the local network', () => {
  it('is in every language of the app', () => {
    expect(Object.keys(texts).sort()).toEqual(LANGS.map((l) => l.code).sort());
    for (const text of Object.values(texts)) expect(text).toContain('SoundTap');
  });
});
