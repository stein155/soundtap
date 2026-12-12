// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The web UI's remaining CSS is a string in GlobalStyle.ts, not a .css file: stylelint reads
// it here, with stylelint.config.mjs (the Safari 15 guards among its rules). `npm run lint`
// runs this file too.
import stylelint from 'stylelint';
import { describe, expect, it } from 'vitest';
import { globalCss } from './GlobalStyle';

// What stylelint says about a sheet, read as a .css file beside this one (from app/frontend,
// where the tests run): it finds stylelint.config.mjs from there.
async function lint(code: string): Promise<string[]> {
  const { results } = await stylelint.lint({ code, codeFilename: 'src/theme/GlobalStyle.css' });
  return results.flatMap((r) =>
    r.warnings.map((w) => `${String(w.line)}:${String(w.column)} ${w.text}`)
  );
}

describe('globalCss', () => {
  it('passes stylelint', async () => {
    expect(await lint(globalCss)).toEqual([]);
  });

  it('keeps to what Safari 15 reads', async () => {
    // A range query is dropped there; overflow: x y too, so its two longhands stay.
    expect(await lint('@media (width <= 380px) {\n  a {\n    order: 1;\n  }\n}\n')).toEqual([
      '1:8 Expected "prefix" media feature range notation (media-feature-range-notation)',
    ]);
    expect(await lint('a {\n  overflow-x: hidden;\n  overflow-y: auto;\n}\n')).toEqual([]);
  });
});
