// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A data-* attribute for the web UI's remaining CSS to find an element by, while the
// parent whose rules space it (Accordion's page) is still styled-components. mark.native.ts
// gives nothing: the app has no CSS.
export function mark(name: string): { dataSet: Record<string, string> } {
  return { dataSet: { [name]: '' } };
}
