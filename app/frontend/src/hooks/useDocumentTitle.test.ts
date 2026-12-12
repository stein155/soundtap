// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect } from 'vitest';
import { renderHook } from '@testing-library/react';
import { useDocumentTitle } from './useDocumentTitle';

// The tab names the room; the home-screen label stays "SoundTap".
describe('useDocumentTitle', () => {
  it('titles the tab after the room and leaves the home-screen label alone', () => {
    document.head.innerHTML = '<meta name="apple-mobile-web-app-title" content="SoundTap" />';
    const { rerender } = renderHook(({ name }) => useDocumentTitle(name), {
      initialProps: { name: 'Keuken' },
    });
    const label = document.querySelector('meta[name="apple-mobile-web-app-title"]');
    expect(document.title).toBe('Keuken · SoundTap');
    expect(label?.getAttribute('content')).toBe('SoundTap');
    rerender({ name: '' });
    expect(document.title).toBe('SoundTap');
  });
});
