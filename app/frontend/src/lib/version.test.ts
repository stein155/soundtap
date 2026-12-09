// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { versionLabel } from './version';
import type { VersionInfo } from './types';

const v = (fields: Partial<VersionInfo>): VersionInfo => ({
  version: '',
  os: '',
  app: '',
  commit: '',
  updatable: false,
  updateMode: 'unmanaged',
  api: 1,
  capabilities: [],
  ...fields,
});

describe('versionLabel', () => {
  it('shows one version when they match', () => {
    expect(versionLabel(v({ version: 'app-v0.1.0', os: '0.1.0', app: '0.1.0' }))).toBe(
      'SoundTap 0.1.0'
    );
  });
  it('shows only the app off a speaker', () => {
    expect(versionLabel(v({ version: 'dev', app: 'dev' }))).toBe('app dev');
  });
  it('falls back to the raw version', () => {
    expect(versionLabel(v({ version: 'firmware' }))).toBe('firmware');
    expect(versionLabel(null)).toBe('');
  });
});
