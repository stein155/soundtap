// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Smoke test of the Android app on a running emulator, for .github/workflows/apps-smoke-android.yml.
// The demo speaker (docs/tools/demo-server.mjs) listens on the host's port 80, which the
// emulator reaches at 10.0.2.2: the app finds it as it finds a real one without mDNS, by asking
// its own /24. Every step is checked against what the demo speaker was told, not the screen alone.
//   node apps-smoke-android.mjs <phone|tv> <out-dir> <apk>
import { execFileSync } from 'node:child_process';
import { mkdirSync, writeFileSync } from 'node:fs';
import { setTimeout as delay } from 'node:timers/promises';

const [kind, out, apk] = process.argv.slice(2);
const DEMO = 'http://127.0.0.1';
mkdirSync(out, { recursive: true });

const adb = (...args) => execFileSync('adb', args, { encoding: 'utf8', maxBuffer: 64 << 20 });
const shell = (...args) => adb('shell', ...args);
const unescape = (s) =>
  s
    .replaceAll('&quot;', '"')
    .replaceAll('&apos;', "'")
    .replaceAll('&lt;', '<')
    .replaceAll('&gt;', '>')
    .replaceAll('&#10;', '\n')
    .replaceAll('&amp;', '&');
const attr = (node, name) => unescape(new RegExp(` ${name}="([^"]*)"`).exec(node)?.[1] ?? '');

let step = 0;
let lastDump = '';
function shot(name) {
  step += 1;
  const png = execFileSync('adb', ['exec-out', 'screencap', '-p'], { maxBuffer: 64 << 20 });
  writeFileSync(`${out}/${String(step).padStart(2, '0')}-${name}.png`, png);
}

function dump() {
  // uiautomator fails now and then while the screen changes: the caller asks again.
  try {
    shell('uiautomator', 'dump', '/sdcard/screen.xml');
    lastDump = shell('cat', '/sdcard/screen.xml');
  } catch {
    lastDump = '';
  }
  return lastDump.match(/<node [^>]*>/g) ?? [];
}

// Where to touch a node: its middle, a third down. The bar at the foot of the page runs on
// under Android's own buttons, which would take a touch in its very middle.
const center = (node) => {
  const [x, y, right, bottom] = attr(node, 'bounds').match(/\d+/g).map(Number);
  return [Math.floor((x + right) / 2), Math.floor(y + (bottom - y) / 3)];
};

// The node on top that is called `label`: by what it says, or by its name for a screen reader,
// which may go on after a comma (the speaker bar's: "Speaker: Keuken, Standby"). A layer over
// the page comes later in the tree, so the last one is taken.
function find(label) {
  // A button's text is in capitals on Android.
  const same = (said) => {
    const [a, b] = [said.toLowerCase(), label.toLowerCase()];
    return a === b || a.startsWith(`${b}, `);
  };
  const is = (node) =>
    typeof label === 'string'
      ? same(attr(node, 'text')) || same(attr(node, 'content-desc'))
      : label(node);
  return dump().findLast(is) ?? null;
}

async function see(label, name = String(label), seconds = 30) {
  for (let i = 0; i < seconds; i++) {
    const node = find(label);
    if (node) {
      console.log(`visible: ${name}`);
      return node;
    }
    await delay(1000);
  }
  throw new Error(`not on the screen: ${name}`);
}

async function tap(label, name = String(label)) {
  const [x, y] = center(await see(label, name));
  shell('input', 'tap', String(x), String(y));
  await delay(1500);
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

async function app() {
  adb('install', '-r', apk);
  shell(
    'am',
    'start',
    '-W',
    '-a',
    'android.intent.action.MAIN',
    '-c',
    `android.intent.category.${kind === 'tv' ? 'LEANBACK_LAUNCHER' : 'LAUNCHER'}`,
    '-n',
    'app.soundtap/.MainActivity'
  );

  // First start: the welcome, the page about the network, then the search of the phone's own
  // network, which ends on the home page of a speaker that plays (the first by name).
  await tap('Next');
  await tap('Continue');
  await see('Speaker: Keuken', 'the home page, on Keuken', 60);
  shot('home');

  // Another speaker of the household.
  await tap('Speaker: Keuken');
  shot('speakers');
  await tap('Woonkamer');
  await see('Speaker: Woonkamer');

  // Stop what plays, and start a preset.
  await tap('Stop · Woonkamer');
  await told('Woonkamer stopped', () => nowOf('woonkamer'), (now) => now.source === 'STANDBY');
  await tap('Pick something to play');
  shot('presets');
  await tap('KEXP 90.3 FM');
  await told('Woonkamer plays preset 2', () => nowOf('woonkamer'), (now) => now.stationId === 's2');
  shot('playing');

  // The volume: the knob, dragged to the right; a TV has a button beside it for the remote.
  await tap('Volume Woonkamer');
  const knob = await see(
    (node) => /^Volume/u.test(attr(node, 'content-desc')) && /SeekBar/u.test(attr(node, 'class')),
    'the volume slider'
  );
  const [x, y] = center(knob);
  shot('volume');
  if (kind === 'tv') await tap('Volume +');
  else shell('input', 'swipe', String(x), String(y), String(x + 200), String(y), '800');
  await told(
    'Woonkamer is louder than 28',
    () => demo('/api/demo/state'),
    (state) => state.volumes.woonkamer > 28
  );
  shot('louder');
}

// A finger that holds something, carries it over and lets go, as slowly as a hand does: the
// launcher takes a widget only once it has opened the home screen under it.
async function drag([fromX, fromY], [toX, toY], name) {
  const touch = (what, x, y) => shell('input', 'motionevent', what, String(x), String(y));
  touch('DOWN', fromX, fromY);
  await delay(1500);
  for (let i = 1; i <= 6; i++) {
    touch('MOVE', Math.floor(fromX + ((toX - fromX) * i) / 6), Math.floor(fromY + ((toY - fromY) * i) / 6));
  }
  await delay(1000);
  shot(name);
  touch('MOVE', toX, toY + 2);
  touch('UP', toX, toY + 2);
  await delay(1500);
  shot(`${name}-dropped`);
}

// A widget from the launcher's list onto the home screen, for Keuken.
async function place(widget, dropY) {
  shell('input', 'keyevent', 'KEYCODE_HOME');
  await delay(2000);
  const [width, height] = shell('wm', 'size').match(/(\d+)x(\d+)/u).slice(1).map(Number);
  const x = Math.floor(width / 2);
  // A long press on an empty part of the home screen opens its menu.
  const at = String(Math.floor(height * 0.62));
  shell('input', 'swipe', String(x), at, String(x), at, '1200');
  await tap('Widgets');
  // The list has every app with widgets; SoundTap's row opens its two.
  for (let i = 0; i < 8 && !find('SoundTap'); i++) {
    shell('input', 'swipe', String(x), String(height * 0.7), String(x), String(height * 0.4), '400');
    await delay(1000);
  }
  await tap('SoundTap');
  shot(`widgets-${widget}`);
  // The launcher drags a widget by its picture, which stands above its name.
  await see(widget);
  const nodes = dump();
  const named = nodes.findLastIndex((node) => attr(node, 'text') === widget);
  const picture = nodes.slice(0, named).findLast((node) => attr(node, 'long-clickable') === 'true');
  const [left, top, right, bottom] = attr(picture, 'bounds').match(/\d+/g).map(Number);
  const [fromX, fromY] = [Math.floor((left + right) / 2), Math.floor((top + bottom) / 2)];
  await drag([fromX, fromY], [x, dropY], `drag-${widget}`);
  await see('Which speaker is this widget for?', 'the widget asks for its speaker');
  shot(`chooser-${widget}`);
  await tap('Keuken');
  // A widget just placed stands in the launcher's frame for resizing, which hides what is in
  // it: Home lets go of the frame.
  await delay(3000);
  shell('input', 'keyevent', 'KEYCODE_HOME');
  await delay(1000);
}

async function widgets() {
  const [width, height] = shell('wm', 'size').match(/(\d+)x(\d+)/u).slice(1).map(Number);
  // The emulator's launcher lacks what a real phone's has: Android 14 takes the right to start
  // an activity from whoever sends a pending intent without asking to keep it, and this
  // launcher does not ask, so a widget's own page, where its speaker is chosen, is blocked as a
  // start from the background and the widget is not placed. The launcher is put back under
  // Android 13's rule (it restarts for it).
  const rule = shell('am', 'compat', 'disable', 'DEFAULT_RESCIND_BAL_PRIVILEGES_FROM_PENDING_INTENT_SENDER', 'com.android.launcher3');
  if (!/Disabled change/u.test(rule)) throw new Error(`the launcher's rule was not changed: ${rule}`);
  await delay(5000);
  // The emulator's home screen has a search bar on its first row and an icon on its last: the
  // three rows between are free. While something is carried the launcher draws the screen
  // smaller, and the heights here are of that drawing. The small widget goes on the first free
  // row: what plays, and its button, which stops radio.
  await place('Player', Math.floor(height * 0.36));
  const button = await see('Stop', 'the Player widget with its stop button');
  await tap('Stop');
  shot('widget-stopped');
  await told('Keuken stopped by the widget', () => nowOf('keuken'), (now) => now.source === 'STANDBY');
  // Off the home screen again, onto the launcher's Remove, which is the left one of two at the
  // top: the large one needs all three rows.
  const [x, y] = center(button);
  await drag([x, y], [Math.floor(width / 4), Math.floor(height * 0.13)], 'drag-remove');
  // Stopped or not, the widget names its speaker; an empty reading of the screen says nothing.
  for (let tries = 0; tries < 5 && dump().length === 0; tries += 1) await delay(1000);
  if (lastDump === '' || lastDump.includes('content-desc="Keuken, '))
    throw new Error('the Player widget is still on the home screen');
  // The large one: the six presets.
  await place('Presets', Math.floor(height * 0.48));
  await tap('1, Radio Paradise', 'the Presets widget with preset 1');
  await told('Keuken plays preset 1 by the widget', () => nowOf('keuken'), (now) => now.stationId === 's1');
  shot('widget-playing');
}

try {
  await app();
  if (kind === 'phone') await widgets();
  console.log('== done');
} catch (error) {
  // The error first: what failed may be the emulator or the speaker these lines ask.
  console.error(error);
  writeFileSync(`${out}/screen.xml`, lastDump);
  shot('failed');
  writeFileSync(`${out}/logcat.txt`, adb('logcat', '-d', '-t', '2000'));
  writeFileSync(`${out}/speaker.json`, JSON.stringify(await demo('/api/demo/state'), null, 2));
  throw error;
}
