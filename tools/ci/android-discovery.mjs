// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The emulator has one fixed LAN. Route two simulated LANs to the demo speaker and a
// read-only Bose stub. Changing the address returned to Expo simulates joining another LAN.
import { execFileSync, spawn } from 'node:child_process';
import { createServer } from 'node:http';
import { setTimeout as delay } from 'node:timers/promises';

const adb = (...args) => execFileSync('adb', args, { encoding: 'utf8' });
const shell = (...args) => adb('shell', ...args);
const demo = spawn('node', ['docs/tools/demo-server.mjs', '.', '8801']);
// The home page of the demo's household. A first visit opens on a speaker that plays, the first
// by name (ADR 0145): not Woonkamer, which plays too and is the one that answers.
const HOME = 'Speaker: Keuken';
let away = false;
let stock = false;
const server = createServer((req, res) => {
  if (req.url === '/ip') return res.end(away ? '192.168.42.5' : '10.23.42.5');
  if (req.url === '/info' && stock && !away) {
    return res.end('<info deviceID="fake"><name>Study</name><type>SoundTouch 10</type></info>');
  }
  res.writeHead(404).end();
}).listen(8800, '127.0.0.1');

async function screen(label, tap = false) {
  let xml = '';
  for (let i = 0; i < 20; i++) {
    await delay(1000);
    shell('uiautomator dump /sdcard/screen.xml');
    xml = shell('cat /sdcard/screen.xml');
    const node = xml.split('<node ').find((n) => n.toLowerCase().includes(label.toLowerCase()));
    if (!node) continue;
    console.log('Visible', label);
    if (tap) {
      const [x, y, right, bottom] = node.match(/bounds="([^"]+)"/)[1].match(/\d+/g).map(Number);
      shell('input', 'tap', Math.floor((x + right) / 2), Math.floor((y + bottom) / 2));
    }
    return xml;
  }
  throw Error(`Missing ${label}: ${xml}`);
}

function route(ip, port, dest) {
  shell(`iptables -t nat -I OUTPUT -p tcp -d ${ip} --dport ${port} -j REDIRECT --to-ports ${dest}`);
}

try {
  adb('root');
  adb('wait-for-device');
  adb('install', 'app/frontend/android/app/build/outputs/apk/release/app-release.apk');
  for (const port of ['tcp:8800', 'tcp:8801']) adb('reverse', port, port);
  for (const net of ['10.23.42', '192.168.42']) {
    shell(`iptables -I OUTPUT -d ${net}.0/24 -j REJECT`);
  }
  route('10.23.42.2', 80, 8801);
  route('10.23.42.2', 8090, 8800);
  route('192.168.42.3', 80, 8801);
  const start = () => shell('am start -n app.soundtap/.MainActivity');
  start();
  await screen('Next', true);
  await screen('Continue', true);
  await screen(HOME);
  shell('am force-stop app.soundtap');
  stock = true;
  route('10.23.42.2', 80, 8800);
  start();
  await screen('Study');
  await screen('Forget', true);
  const idle = await screen('Search again');
  if (idle.includes('Searching your Wi-Fi') || idle.toLowerCase().includes('forget')) throw Error('Stale UI');
  away = true;
  await screen(HOME);
  console.log('Recovered on second network');
} catch (error) {
  console.error(shell('logcat -d -t 150 ReactNativeJS:V AndroidRuntime:E "*:S"'));
  throw error;
} finally {
  demo.kill();
  server.close();
}
