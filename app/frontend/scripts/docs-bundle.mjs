// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Puts Scalar, which draws the API reference (/api/docs, app/internal/web/docs.html), beside
// the built page: run after `vite build` by `npm run build`. The speaker serves it itself, so
// the reference works on a network with no internet.
//
//   node scripts/docs-bundle.mjs [dist]   (default: $SOUNDTAP_WEB_OUT_DIR, as vite.config.mjs)
//
// Scalar's own one-file build, gzipped here: it is 4.9 MB, 1.4 MB gzipped, and a speaker that
// compressed it would spend seconds of its one core and the memory to keep it. Outside
// assets/, which the speaker compresses when it starts.
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { gzipSync } from 'node:zlib';

const root = resolve(import.meta.dirname, '..');
const dist = resolve(
  root,
  process.argv[2] ?? process.env.SOUNDTAP_WEB_OUT_DIR ?? '../internal/web/dist'
);
const script = readFileSync(
  join(root, 'node_modules/@scalar/api-reference/dist/browser/standalone.js')
);
const packed = gzipSync(script, { level: 9 });
mkdirSync(join(dist, 'docs'), { recursive: true });
writeFileSync(join(dist, 'docs/scalar.js.gz'), packed);
process.stdout.write(`docs bundle: Scalar, ${(packed.length / 1e6).toFixed(2)} MB gzipped\n`);
