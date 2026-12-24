// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Makes the website's demo from the built web UI: the same app, with the demo speakers in the
// page instead of a speaker behind /api (demo-page.mjs). `make demo` runs it; the site's build
// (root_pages.py) puts the result at /demo/.
// Usage: node build-demo.mjs <dist-dir> <out-dir>
import {
  cpSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { drawing, drawings } from "./demo-speaker.mjs";

const [dist, out] = process.argv.slice(2);
if (!dist || !out) {
  console.error("usage: node build-demo.mjs <dist-dir> <out-dir>");
  process.exit(2);
}
const here = dirname(fileURLToPath(import.meta.url));
rmSync(out, { recursive: true, force: true });
cpSync(dist, out, { recursive: true });

// Nobody installs the demo: no launch pictures, no manifest, and out of search engines.
rmSync(join(out, "splash"), { recursive: true, force: true });
rmSync(join(out, "manifest.webmanifest"), { force: true });
const html = readFileSync(join(out, "index.html"), "utf8")
  .replace(/\s*<link\s+rel="apple-touch-startup-image"[^>]*>/g, "")
  .replace(/\s*<link\s+rel="manifest"[^>]*>/, "");
const entry = html.indexOf('<script type="module"');
if (entry < 0) throw new Error("index.html has no module script to go before");
writeFileSync(
  join(out, "index.html"),
  `${html.slice(0, entry)}<meta name="robots" content="noindex" />
    <script type="module" src="./demo-page.js"></script>
    ${html.slice(entry)}`,
);

// The landing page shows the demo in a drawn phone, for which the browser reports no safe area:
// the app then reads the one demo-page.mjs sets.
const INSET = /env\(\s*safe-area-inset-(top|bottom)\s*(?:,[^()]*)?\)/g;
for (const file of readdirSync(out, { recursive: true })) {
  if (!/\.(?:css|html|js)$/.test(file)) continue;
  const code = readFileSync(join(out, file), "utf8");
  const own = code.replace(
    INSET,
    (env, side) => `var(--phone-inset-${side}, ${env})`,
  );
  if (own !== code) writeFileSync(join(out, file), own);
}

// As .js, which every web server names JavaScript.
for (const name of ["demo-page", "demo-speaker", "demo-podcasts"]) {
  const code = readFileSync(join(here, `${name}.mjs`), "utf8");
  writeFileSync(
    join(out, `${name}.js`),
    code.replace(/from "\.\/(demo-\w+)\.mjs"/g, 'from "./$1.js"'),
  );
}
for (const [kind, name] of drawings()) {
  const file = join(out, "art", kind, `${name}.svg`);
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, drawing(kind, name));
}
