// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// soundtap/no-leaked-string (eslint.config.mjs) on a component, linted as src/App.tsx with the
// project's own config: `{label && <X />}` renders '' for an empty label.
import { ESLint } from 'eslint';
import { describe, expect, it } from 'vitest';

async function leaks(body: string): Promise<number[]> {
  const code = `export function Row({ label, note, on }: { label: string; note?: string | null; on: boolean }) {
  return <p>{${body}}</p>;
}
`;
  const [result] = await new ESLint().lintText(code, { filePath: 'src/App.tsx' });
  return (result?.messages ?? [])
    .filter((m) => m.ruleId === 'soundtap/no-leaked-string')
    .map((m) => m.column);
}

describe('soundtap/no-leaked-string', () => {
  it("finds a string that can be empty left of a JSX child's &&", async () => {
    expect(await leaks('label && <b>{label}</b>')).toEqual([14]);
    expect(await leaks('note && <b>{note}</b>')).toEqual([14]);
    expect(await leaks('on && label && <b>{label}</b>')).toEqual([14]);
  });

  it('passes a comparison, a boolean and Boolean()', async () => {
    expect(await leaks("label !== '' && <b>{label}</b>")).toEqual([]);
    expect(await leaks('on && <b>{label}</b>')).toEqual([]);
    expect(await leaks('Boolean(note) && <b>{note}</b>')).toEqual([]);
  });

  it.each(['src/native/FirstStart.tsx', 'src/shell/Splash.native.tsx'])(
    "checks the phone app's %s too",
    async (file) => {
      const eslint = new ESLint();
      expect(await eslint.isPathIgnored(file)).toBe(false);
      const rules = (await eslint.calculateConfigForFile(file))?.rules ?? {};
      expect([rules['soundtap/no-leaked-string']].flat()[0]).toBe(2);
    }
  );
}, 120_000);
