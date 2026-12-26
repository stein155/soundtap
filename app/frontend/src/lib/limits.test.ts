// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { fitName } from './limits';

describe('fitName', () => {
  it('keeps a name that fits and cuts one that does not at a whole character', () => {
    expect(fitName('Kitchen')).toBe('Kitchen');
    expect(fitName('中'.repeat(30))).toBe('中'.repeat(21));
    // An emoji takes four bytes: one that would end past byte 63 goes whole.
    expect(fitName(`${'a'.repeat(60)}🔊`)).toBe('a'.repeat(60));
    // An accent written apart from its letter stays with it, or takes the letter along.
    expect(fitName(`${'a'.repeat(60)}e\u0301x`)).toBe(`${'a'.repeat(60)}e\u0301`);
    expect(fitName(`${'a'.repeat(62)}e\u0301`)).toBe('a'.repeat(62));
    // A joined emoji cut after its joiner keeps the part before it.
    expect(fitName(`${'a'.repeat(55)}👨\u200d👩`)).toBe(`${'a'.repeat(55)}👨`);
  });
});
