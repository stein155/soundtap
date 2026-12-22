// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// soundtap/disable-reason and reportUnusedDisableDirectives (eslint.config.mjs), linted as
// src/main.ts with the project's own config: an eslint-disable says why, and one that
// suppresses nothing fails.
import { ESLint } from 'eslint';
import { describe, expect, it } from 'vitest';

// The rules behind each error in code.
async function errors(code: string): Promise<(string | null)[]> {
  const [result] = await new ESLint().lintText(code, { filePath: 'src/main.ts' });
  return (result?.messages ?? []).filter((m) => m.severity === 2).map((m) => m.ruleId);
}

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

  it('fails one that suppresses nothing', async () => {
    expect(await errors(`// eslint-disable-next-line no-console -- why\n${allowed}`)).toEqual([
      null,
    ]);
  });
}, 120_000);
