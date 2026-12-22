// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Metro, and TypeScript with a platform's moduleSuffixes (tsconfig.app.json,
// tsconfig.desktop.json), try each extension in turn (ts before tsx) and the platform's twin
// only within one: for `./x`, x.ts wins over x.native.tsx or x.desktop.tsx. So a platform's
// side of a twin must not be .tsx beside a web side that is .ts, or that platform runs (or is
// typechecked against) the web's.
import { describe, expect, it } from 'vitest';

// Every module under src, by path; none is loaded.
const files = [...Object.keys(import.meta.glob('../**/*.{ts,tsx}'))];
const TWIN = /\.(?:native|desktop|web|ios|android)\.tsx$/u;

describe("a platform's side of a twin", () => {
  it('is found for the app and the desktop', () => {
    expect(files.filter((f) => f.endsWith('.native.tsx')).length).toBeGreaterThan(10);
    expect(files.filter((f) => f.endsWith('.desktop.tsx')).length).toBeGreaterThan(2);
  });

  it("is not shadowed by the web's side", () => {
    const shadowed = files.filter((f) => TWIN.test(f) && files.includes(f.replace(TWIN, '.ts')));
    expect(shadowed).toEqual([]);
  });
});
