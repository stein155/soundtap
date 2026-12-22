// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Metro, as TypeScript with tsconfig.app.json, tries each extension in turn (ts before tsx)
// and the platform's twin only within one: for `./x`, x.ts wins over x.native.tsx. So the
// app's side of a twin must have its web side's extension, or the app runs the web's.
import { describe, expect, it } from 'vitest';

// Every module under src, by path; none is loaded.
const files = new Set(Object.keys(import.meta.glob('../**/*.{ts,tsx}')));

describe("the app's side of a twin", () => {
  it("is not shadowed by the web's side", () => {
    const shadowed = [...files].filter(
      (f) => f.endsWith('.native.tsx') && files.has(f.replace(/\.native\.tsx$/u, '.ts'))
    );
    expect([...files].filter((f) => f.endsWith('.native.tsx')).length).toBeGreaterThan(10);
    expect(shadowed).toEqual([]);
  });
});
