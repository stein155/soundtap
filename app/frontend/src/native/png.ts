// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Just enough PNG for the app to read a picture's pixels and hand a drawn one back
// (ui/pixels.native.tsx): 8-bit RGB or RGBA in, RGBA out, no interlacing.
/* eslint-disable no-bitwise -- PNG's filters and its CRC are byte arithmetic */
import { unzlibSync, zlibSync } from 'fflate';

export interface Pixels {
  readonly width: number;
  readonly height: number;
  // RGBA, a row after another.
  readonly rgba: Uint8Array;
}

const SIGNATURE = [137, 80, 78, 71, 13, 10, 26, 10];
// Colour type 2 is RGB, 6 RGBA.
const CHANNELS: Record<number, number> = { 2: 3, 6: 4 };

const u32 = (b: Uint8Array, i: number) =>
  ((b[i] ?? 0) * 0x1000000 + ((b[i + 1] ?? 0) << 16) + ((b[i + 2] ?? 0) << 8) + (b[i + 3] ?? 0)) >>>
  0;

interface Header {
  width: number;
  height: number;
  channels: number;
  data: Uint8Array;
}

// The header's size and colour type, and the picture's compressed data, all IDATs joined.
function chunks(png: Uint8Array): Header | null {
  if (SIGNATURE.some((v, i) => png[i] !== v)) return null;
  let width = 0;
  let height = 0;
  let channels = 0;
  const parts: Uint8Array[] = [];
  for (let at = 8; at + 8 <= png.length;) {
    const size = u32(png, at);
    const type = String.fromCharCode(...png.subarray(at + 4, at + 8));
    const body = png.subarray(at + 8, at + 8 + size);
    if (type === 'IHDR') {
      width = u32(body, 0);
      height = u32(body, 4);
      // Bit depth 8 only. Interlaced pictures are not read.
      if (body[8] !== 8 || body[12] !== 0) return null;
      channels = CHANNELS[body[9] ?? 0] ?? 0;
    } else if (type === 'IDAT') parts.push(body);
    at += 12 + size;
  }
  if (width === 0 || height === 0 || channels === 0) return null;
  return { width, height, channels, data: joined(parts) };
}

function joined(parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}

// The Paeth predictor of the PNG spec.
function paeth(a: number, b: number, c: number): number {
  const p = a + b - c;
  const pa = Math.abs(p - a);
  const pb = Math.abs(p - b);
  const pc = Math.abs(p - c);
  if (pa <= pb && pa <= pc) return a;
  return pb <= pc ? b : c;
}

// One scanline put back from its filter, in place, given the one above it.
function unfilter(kind: number, line: Uint8Array, up: Uint8Array, bpp: number): void {
  for (let i = 0; i < line.length; i++) {
    const a = i >= bpp ? (line[i - bpp] ?? 0) : 0;
    const b = up[i] ?? 0;
    const c = i >= bpp ? (up[i - bpp] ?? 0) : 0;
    const add = [0, a, b, (a + b) >> 1, paeth(a, b, c)][kind] ?? 0;
    line[i] = ((line[i] ?? 0) + add) & 0xff;
  }
}

export function decodePng(png: Uint8Array): Pixels | null {
  const head = chunks(png);
  if (!head) return null;
  const { width, height, channels } = head;
  const raw = unzlibSync(head.data);
  const stride = width * channels;
  const rgba = new Uint8Array(width * height * 4);
  let up = new Uint8Array(stride);
  for (let y = 0; y < height; y++) {
    const start = y * (stride + 1);
    const line = raw.slice(start + 1, start + 1 + stride);
    unfilter(raw[start] ?? 0, line, up, channels);
    for (let x = 0; x < width; x++) {
      const o = (y * width + x) * 4;
      rgba.set(line.subarray(x * channels, x * channels + 3), o);
      rgba[o + 3] = channels === 4 ? (line[x * channels + 3] ?? 255) : 255;
    }
    up = line;
  }
  return { width, height, rgba };
}

const CRC_TABLE = Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = (c & 1) === 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});

function crc32(bytes: Uint8Array): number {
  let c = 0xffffffff;
  for (const b of bytes) c = (CRC_TABLE[(c ^ b) & 0xff] ?? 0) ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

function chunk(type: string, body: Uint8Array): Uint8Array {
  const out = new Uint8Array(12 + body.length);
  const view = new DataView(out.buffer);
  view.setUint32(0, body.length);
  for (let i = 0; i < 4; i++) out[4 + i] = type.charCodeAt(i);
  out.set(body, 8);
  view.setUint32(8 + body.length, crc32(out.subarray(4, 8 + body.length)));
  return out;
}

// RGBA pixels as a PNG, every scanline unfiltered.
export function encodePng({ width, height, rgba }: Pixels): Uint8Array {
  const head = new Uint8Array(13);
  const view = new DataView(head.buffer);
  view.setUint32(0, width);
  view.setUint32(4, height);
  head.set([8, 6, 0, 0, 0], 8);
  const raw = new Uint8Array(height * (width * 4 + 1));
  for (let y = 0; y < height; y++)
    raw.set(rgba.subarray(y * width * 4, (y + 1) * width * 4), y * (width * 4 + 1) + 1);
  return joined([
    new Uint8Array(SIGNATURE),
    chunk('IHDR', head),
    chunk('IDAT', zlibSync(raw)),
    chunk('IEND', new Uint8Array(0)),
  ]);
}

export function fromBase64(text: string): Uint8Array {
  const bin = atob(text);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function toBase64(bytes: Uint8Array): string {
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000)
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}
