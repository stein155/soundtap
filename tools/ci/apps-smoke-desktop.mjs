// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Smoke test of the built desktop app, for .github/workflows/apps-smoke-desktop.yml. tauri-driver
// (WebDriver for the app's own web view) starts the app; the demo speaker
// (docs/tools/demo-server.mjs) answers on this machine's LAN address and is announced over mDNS,
// so the app finds it as it finds a real one. Every step is checked against what the demo
// speaker was told, not the window alone.
//   node apps-smoke-desktop.mjs <app> <demo-origin> <out-dir>
import { mkdirSync, writeFileSync } from 'node:fs';
import { setTimeout as delay } from 'node:timers/promises';

const [application, DEMO, out] = process.argv.slice(2);
const DRIVER = 'http://127.0.0.1:4444';
mkdirSync(out, { recursive: true });

async function driver(method, path, body) {
  const r = await fetch(`${DRIVER}${path}`, {
    method,
    headers: { 'content-type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const { value } = await r.json();
  if (!r.ok) throw new Error(`${method} ${path}: ${value?.message ?? r.status}`);
  return value;
}

const { sessionId } = await driver('POST', '/session', {
  capabilities: { alwaysMatch: { 'tauri:options': { application } } },
});
const session = `/session/${sessionId}`;

// The element on top that is called `label`: by its name for a screen reader, which may go on
// after a comma (the speaker bar's: "Speaker: Keuken, Standby"), or by what it says itself. A
// layer over the page comes later in the document, so the last one is taken.
const FIND = `
  const label = arguments[0];
  const shown = (el) => el.getClientRects().length > 0;
  const own = (el) =>
    [...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim();
  const all = [...document.querySelectorAll('body *')].filter(shown);
  const named = (el) => {
    const name = el.getAttribute('aria-label') ?? '';
    return name === label || name.startsWith(label + ', ');
  };
  return all.findLast((el) => named(el) || own(el) === label) ?? null;
`;
const find = async (label) => driver('POST', `${session}/execute/sync`, { script: FIND, args: [label] });
const idOf = (element) => Object.values(element)[0];

let step = 0;
async function shot(name) {
  step += 1;
  const png = await driver('GET', `${session}/screenshot`);
  writeFileSync(`${out}/${String(step).padStart(2, '0')}-${name}.png`, Buffer.from(png, 'base64'));
}

async function see(label, seconds = 30) {
  for (let i = 0; i < seconds; i++) {
    const element = await find(label).catch(() => null);
    if (element) {
      console.log(`visible: ${label}`);
      return idOf(element);
    }
    await delay(1000);
  }
  throw new Error(`not in the window: ${label}`);
}

async function click(label) {
  await driver('POST', `${session}/element/${await see(label)}/click`, {});
  await delay(1000);
}

const demo = async (path) => (await fetch(`${DEMO}${path}`)).json();
const nowOf = async (id) => demo(`/api/devices/${id}/api/now`);

// What the demo speaker was told, within a few seconds.
async function told(what, read, ok) {
  let last;
  for (let i = 0; i < 20; i++) {
    last = await read();
    if (ok(last)) {
      console.log(`speaker: ${what}`);
      return;
    }
    await delay(1000);
  }
  throw new Error(`the speaker was not told: ${what}; it says ${JSON.stringify(last)}`);
}

try {
  // First start: nothing kept, so the network is searched, and the one speaker announced there
  // opens on the home page of a speaker that plays (the first by name).
  await see('Speaker: Keuken', 60);
  await shot('home');

  // Another speaker of the household.
  await click('Speaker: Keuken');
  await shot('speakers');
  await click('Woonkamer');
  await see('Speaker: Woonkamer');

  // Stop what plays, and start a preset.
  await click('Stop · Woonkamer');
  await told('Woonkamer stopped', () => nowOf('woonkamer'), (now) => now.source === 'STANDBY');
  await click('Pick something to play');
  await shot('presets');
  await click('KEXP 90.3 FM');
  await told('Woonkamer plays preset 2', () => nowOf('woonkamer'), (now) => now.stationId === 's2');
  await shot('playing');

  // The volume, by the slider's keys: three steps up from 28.
  await click('Volume Woonkamer');
  let slider;
  for (let tries = 0; tries < 20 && !slider; tries += 1) {
    slider = await driver('POST', `${session}/execute/sync`, {
      script: `return [...document.querySelectorAll('[role=slider][aria-label=Volume]')]
        .findLast((el) => el.getClientRects().length > 0) ?? null`,
      args: [],
    });
    if (!slider) await delay(500);
  }
  if (!slider) throw new Error('not in the window: the volume slider');
  // U+E014 is WebDriver's right arrow key.
  await driver('POST', `${session}/element/${idOf(slider)}/value`, { text: '\uE014'.repeat(3) });
  await told('Woonkamer is at 31', () => demo('/api/demo/state'), (state) => state.volumes.woonkamer === 31);
  await shot('louder');
  console.log('== done');
} catch (error) {
  console.error(error);
  await shot('failed').catch(() => undefined);
  const page = await driver('GET', `${session}/source`).catch((e) => String(e));
  writeFileSync(`${out}/page.html`, page);
  writeFileSync(`${out}/speaker.json`, JSON.stringify(await demo('/api/demo/state').catch((e) => String(e)), null, 2));
  throw error;
} finally {
  await driver('DELETE', session).catch(() => undefined);
}
