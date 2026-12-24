// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Where a path on the speaker is fetched from. The web page is served by the speaker, so a
// path stays as it is; the app has no page origin and puts its gateway speaker's address in
// front (origin.native.ts).
export function absolute(url: string): string {
  return url;
}

// The page is as new as the speaker that serves it, which answers to its own id: nothing to
// work around (origin.native.ts).
export async function gatewayIs(_id: string): Promise<boolean> {
  return Promise.resolve(false);
}
