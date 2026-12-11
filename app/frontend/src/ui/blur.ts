// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The web's `filter: blur()` on a picture, worked out on its pixels for the app, which has
// no filters (ui/Picture.native.tsx): the picture fitted into a box, then a Gaussian blur
// with the same deviation, the world outside the box transparent as CSS has it, so the
// edges fade out the same way.
import type { Pixels } from '../native/png';

// The picture laid into w by h as object-fit lays it: `cover` fills the box and cuts what
// sticks out, `fill` stretches. Sampled between pixels (bilinear).
export function fitInto(src: Pixels, w: number, h: number, fit: 'cover' | 'fill'): Pixels {
  const sx = fit === 'fill' ? src.width / w : Math.min(src.width / w, src.height / h);
  const sy = fit === 'fill' ? src.height / h : sx;
  const ox = (src.width - w * sx) / 2;
  const oy = (src.height - h * sy) / 2;
  const rgba = new Uint8Array(w * h * 4);
  const at = (x: number, y: number, c: number) => {
    const cx = Math.min(src.width - 1, Math.max(0, x));
    const cy = Math.min(src.height - 1, Math.max(0, y));
    return src.rgba[(cy * src.width + cx) * 4 + c] ?? 0;
  };
  for (let y = 0; y < h; y++)
    for (let x = 0; x < w; x++) {
      const fx = ox + (x + 0.5) * sx - 0.5;
      const fy = oy + (y + 0.5) * sy - 0.5;
      const x0 = Math.floor(fx);
      const y0 = Math.floor(fy);
      const dx = fx - x0;
      const dy = fy - y0;
      for (let c = 0; c < 4; c++) {
        const top = at(x0, y0, c) * (1 - dx) + at(x0 + 1, y0, c) * dx;
        const bottom = at(x0, y0 + 1, c) * (1 - dx) + at(x0 + 1, y0 + 1, c) * dx;
        rgba[(y * w + x) * 4 + c] = Math.round(top * (1 - dy) + bottom * dy);
      }
    }
  return { width: w, height: h, rgba };
}

function kernel(sigma: number): Float32Array {
  const r = Math.max(1, Math.ceil(sigma * 3));
  const k = new Float32Array(r * 2 + 1);
  let sum = 0;
  for (let i = -r; i <= r; i++) {
    const v = Math.exp(-(i * i) / (2 * sigma * sigma));
    k[i + r] = v;
    sum += v;
  }
  return k.map((v) => v / sum);
}

// One pass of the blur along a line of `n` pixels, `step` apart in `from` (premultiplied
// RGBA as floats), into `to`. Beyond the ends is transparent.
function pass(
  from: Float32Array,
  to: Float32Array,
  k: Float32Array,
  line: { start: number; step: number; n: number }
): void {
  const r = (k.length - 1) / 2;
  for (let i = 0; i < line.n; i++)
    for (let c = 0; c < 4; c++) {
      let v = 0;
      for (let j = -r; j <= r; j++) {
        const p = i + j;
        if (p >= 0 && p < line.n)
          v += (from[(line.start + p * line.step) * 4 + c] ?? 0) * (k[j + r] ?? 0);
      }
      to[(line.start + i * line.step) * 4 + c] = v;
    }
}

// The pixels blurred with deviation `sigma` (in pixels), the box's outside transparent.
export function gaussian({ width: w, height: h, rgba }: Pixels, sigma: number): Pixels {
  const k = kernel(sigma);
  const a = new Float32Array(w * h * 4);
  for (let i = 0; i < w * h; i++) {
    const alpha = (rgba[i * 4 + 3] ?? 0) / 255;
    for (let c = 0; c < 3; c++) a[i * 4 + c] = (rgba[i * 4 + c] ?? 0) * alpha;
    a[i * 4 + 3] = alpha;
  }
  const b = new Float32Array(a.length);
  for (let y = 0; y < h; y++) pass(a, b, k, { start: y * w, step: 1, n: w });
  for (let x = 0; x < w; x++) pass(b, a, k, { start: x, step: w, n: h });
  const out = new Uint8Array(w * h * 4);
  for (let i = 0; i < w * h; i++) {
    const alpha = a[i * 4 + 3] ?? 0;
    for (let c = 0; c < 3; c++)
      out[i * 4 + c] = alpha > 0 ? Math.round((a[i * 4 + c] ?? 0) / alpha) : 0;
    out[i * 4 + 3] = Math.round(alpha * 255);
  }
  return { width: w, height: h, rgba: out };
}
