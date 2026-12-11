// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's gateway: the speaker it reaches every other one through, as the web page reaches
// them through the speaker that served it (lib/base.ts apiURL). Set once one answers
// (shell/Gateway.native.tsx); until then a path goes nowhere.
let gateway = '';

export function setGateway(origin: string): void {
  gateway = origin.replace(/\/+$/u, '');
}

// A path on the gateway as a full URL; a URL that already names its host stays as it is.
export function absolute(url: string): string {
  return url.startsWith('/') ? gateway + url : url;
}
