// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// soundtap/disable-reason and reportUnusedDisableDirectives (eslint.config.mjs), linted as
// src/main.ts with the project's own config: an eslint-disable says why, and one that
// suppresses nothing fails. One that names no rule would turn off disable-reason's own
// report too, so the sources are searched for it here instead.
import { ESLint } from 'eslint';
import { describe, expect, it } from 'vitest';

// The rules behind each error in code.
async function errors(code: string): Promise<(string | null)[]> {
  const [result] = await new ESLint().lintText(code, { filePath: 'src/main.ts' });
  return (result?.messages ?? []).filter((m) => m.severity === 2).map((m) => m.ruleId);
}

// Every source under src but this one, as text.
const sources = import.meta.glob<string>(['../**/*.{ts,tsx,js,mjs}', '!./disableReason.test.ts'], {
  query: '?raw',
  import: 'default',
  eager: true,
});

const flagged = 'console.info(1);';
const allowed = 'console.error(1);';

describe('eslint-disable comments', () => {
  it('needs a reason', async () => {
    const reason = ['soundtap/disable-reason'];
    expect(await errors(`// eslint-disable-next-line no-console\n${flagged}`)).toEqual(reason);
    expect(await errors(`/* eslint-disable no-console */\n${flagged}`)).toEqual(reason);
    expect(await errors(`${flagged} // eslint-disable-line no-console`)).toEqual(reason);
  });

  it('passes one with a reason', async () => {
    expect(await errors(`// eslint-disable-next-line no-console -- why\n${flagged}`)).toEqual([]);
    expect(await errors(`/* eslint-disable no-console -- why */\n${flagged}`)).toEqual([]);
  });

  it('names the rules it turns off', () => {
    const unlimited = /eslint-disable(?:-next-line|-line)?\s*(?:\*\/|--|$)/mu;
    expect(Object.keys(sources).length).toBeGreaterThan(100);
    const found = Object.entries(sources).filter(([, text]) => unlimited.test(text));
    expect(found.map(([file]) => file)).toEqual([]);
    expect(unlimited.test('/* eslint-disable */')).toBe(true);
    expect(unlimited.test('x; // eslint-disable-line')).toBe(true);
    expect(unlimited.test('// eslint-disable-next-line -- why')).toBe(true);
    expect(unlimited.test('// eslint-disable-next-line no-console -- why')).toBe(false);
  });

  it('fails one that suppresses nothing', async () => {
    expect(await errors(`// eslint-disable-next-line no-console -- why\n${allowed}`)).toEqual([
      null,
    ]);
  });
}, 120_000);
