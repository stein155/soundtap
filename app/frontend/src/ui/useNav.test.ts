// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import * as tv from './tv';
import { navMode } from './useNav';

// Choice 33: a drawer on a phone, a rail from 720 px, a sidebar from 1100 px.
describe('navMode', () => {
  it('keeps the drawer on a phone, also held sideways', () => {
    expect(navMode(390, 844)).toBe('drawer');
    expect(navMode(844, 390)).toBe('drawer');
    expect(navMode(719, 900)).toBe('drawer');
  });

  it('puts a rail beside the page in a smaller window', () => {
    expect(navMode(720, 600)).toBe('rail');
    expect(navMode(1099, 800)).toBe('rail');
  });

  it('opens the menu as a sidebar where there is room', () => {
    expect(navMode(1100, 600)).toBe('sidebar');
    expect(navMode(1920, 1080)).toBe('sidebar');
  });

  describe('on a TV', () => {
    afterEach(() => {
      vi.restoreAllMocks();
    });

    it('keeps the rail, whatever the screen, for a press to the left to reach', () => {
      vi.spyOn(tv, 'isTV').mockReturnValue(true);
      expect(navMode(960, 540)).toBe('rail');
      expect(navMode(1920, 1080)).toBe('rail');
    });
  });
});
