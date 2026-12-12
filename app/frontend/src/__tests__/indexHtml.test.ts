// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import html from '../../index.html?raw';
import manifest from '../../public/manifest.webmanifest?raw';

// Stray text in <head> ends it on the spot: it shows at the top of the page, and every
// tag after it lands in <body>, where iOS ignores its launch images.
describe('index.html', () => {
  it('keeps the head intact', () => {
    const { body } = new DOMParser().parseFromString(html, 'text/html');
    const text = [...body.childNodes].filter((node) => node.nodeType === Node.TEXT_NODE);
    expect(text.map((node) => node.textContent?.trim()).join('')).toBe('');
    expect(body.querySelector('link, meta, title')).toBeNull();
  });

  // A phone offers these as the home-screen label; the tab title names the room.
  it('names the home-screen app SoundTap', () => {
    const { head } = new DOMParser().parseFromString(html, 'text/html');
    const meta = (name: string) =>
      head.querySelector(`meta[name="${name}"]`)?.getAttribute('content');
    expect(meta('apple-mobile-web-app-title')).toBe('SoundTap');
    expect(meta('application-name')).toBe('SoundTap');
    expect(JSON.parse(manifest)).toMatchObject({ name: 'SoundTap', short_name: 'SoundTap' });
  });
});
