// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The IPv4 addresses a speaker is reached at by the apps: private (RFC 1918), link-local and
// the setup address 192.0.2.1. Desktop requests (desktop/http.ts), the desktop capability and
// its Rust discovery (app/desktop/src-tauri) and the phone's discovery all use this scope; a
// public address, or a router name such as kitchen.lan, is out of it.

// Dotted decimal without padding: stacks read 010 as octal, so it would mean another host.
const OCTET = /^(?:0|[1-9]\d{0,2})$/u;

function inScope([a, b, c, d]: number[]): boolean {
  return (
    a === 10 ||
    (a === 172 && b !== undefined && b >= 16 && b <= 31) ||
    (a === 192 && b === 168) ||
    (a === 169 && b === 254) ||
    (a === 192 && b === 0 && c === 2 && d === 1)
  );
}

export function isSpeakerIPv4(address: string): boolean {
  const o = address.split('.');
  return (
    o.length === 4 && o.every((n) => OCTET.test(n) && Number(n) <= 255) && inScope(o.map(Number))
  );
}
