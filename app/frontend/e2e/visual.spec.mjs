// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Every screen of the web UI against the demo speaker, compared pixel for pixel with the
// reference shots in screenshots/ (ADR 0141): moving a component to React Native must not
// change what the web UI looks like. After a change that is meant to show,
// `make update-e2e-screens` takes new reference shots in the same pinned image.
import { expect, test } from './demo.mjs';

const tap = (p, name) =>
  p
    .getByRole('button', { name })
    .or(p.getByRole('menuitem', { name }))
    .or(p.getByRole('link', { name }))
    .first()
    .click();

// A page from the menu drawer.
const menu = async (p, name) => {
  await tap(p, 'Menu');
  await p.waitForTimeout(500);
  await p.getByRole('dialog', { name: 'Menu' }).getByRole('button', { name }).first().click();
};

// Settings, then one row after the other: each waits for the one before it. The newest
// page is the last one in the document.
const settings = async (p, ...path) => {
  await menu(p, /^Settings/u);
  await path.reduce(async (before, name) => {
    await before;
    await p.waitForTimeout(500);
    await p.getByRole('button', { name }).last().click();
  }, Promise.resolve());
};

// What each screen takes to reach from the home page.
const SCENES = {
  home: () => Promise.resolve(),
  presets: (p) => tap(p, 'Presets'),
  speaker: (p) => tap(p, /^Speaker: /u),
  volume: (p) => tap(p, /^Volume /u),
  now: (p) => tap(p, /^Open player: /u),
  menu: (p) => tap(p, 'Menu'),
  spotify: (p) => menu(p, /^Spotify/u),
  playlist: async (p) => {
    await menu(p, /^Spotify/u);
    await p.waitForTimeout(800);
    await p.getByText('Sunday Morning').first().click();
  },
  tunein: (p) => menu(p, /^TuneIn/u),
  'tunein-search': async (p) => {
    await menu(p, /^TuneIn/u);
    await p.waitForTimeout(800);
    await p.getByRole('button', { name: /^Search TuneIn/u }).click();
  },
  'stream-link': async (p) => {
    await menu(p, /^TuneIn/u);
    await p.waitForTimeout(800);
    await p.getByRole('button', { name: /^Search TuneIn/u }).click();
    await p.waitForTimeout(500);
    await p.getByRole('button', { name: /^Play from a link/u }).click();
  },
  recent: (p) => tap(p, 'Recently played'),
  'media-servers': (p) => menu(p, /^Media servers/u),
  settings: (p) => settings(p),
  'settings-speaker': (p) => settings(p, /^Woonkamer/u),
  'settings-sound': (p) => settings(p, /^Woonkamer/u, /^Sound/u),
  'settings-alarm': (p) => settings(p, /^Woonkamer/u, /^Alarm/u),
  'settings-stereo-pair': (p) => settings(p, /^Woonkamer/u, /^Stereo pair/u),
  'settings-wifi': (p) => settings(p, /^Woonkamer/u, /^Wi-Fi/u),
  'settings-updates': (p) => settings(p, /^Woonkamer/u, /^Updates/u),
  'settings-name': (p) => settings(p, /^Woonkamer/u, /^Name/u),
  'settings-wifi-find': async (p) => {
    await settings(p, /^Woonkamer/u, /^Wi-Fi/u, 'Find a network');
    await p.getByText('HomeNet').first().waitFor();
  },
  'settings-wifi-join': async (p) => {
    await settings(p, /^Woonkamer/u, /^Wi-Fi/u, 'Find a network');
    await p.getByText('HomeNet').first().click();
    await p
      .getByLabel(/Password/u)
      .first()
      .waitFor();
  },
  'settings-support': (p) => settings(p, /^Woonkamer/u, /^Help and support/u),
  'settings-developer': (p) => settings(p, /^Woonkamer/u, /^For developers/u),
  'settings-soundbar': (p) => settings(p, /^TV/u),
  'settings-integrations': (p) => settings(p, /^Integrations/u),
  'settings-mqtt': (p) => settings(p, /^Integrations/u, /^MQTT/u),
  'settings-airplay': (p) => settings(p, /^Integrations/u, /^AirPlay/u),
  'settings-language': (p) => settings(p, /^Language/u),
  'settings-about': async (p) => {
    await settings(p, /^About SoundTap/u);
    await expect(p.getByRole('link', { name: 'Support SoundTap' })).toHaveAttribute(
      'href',
      'https://github.com/sponsors/stein155'
    );
  },
};

const SIZES = {
  phone: { width: 390, height: 844 },
  desktop: { width: 1280, height: 800 },
};

for (const scheme of ['light', 'dark']) {
  for (const [size, viewport] of Object.entries(SIZES)) {
    for (const [scene, steps] of Object.entries(SCENES)) {
      // The desktop layout differs from the phone's in the home page and its layers.
      if (size === 'desktop' && scene.startsWith('settings-')) continue;
      test(`${scene} ${size} ${scheme}`, async ({ page }) => {
        await page.setViewportSize(viewport);
        await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
        // The demo's recent stations stopped on fixed days: "31 days ago" must not drift.
        await page.clock.setFixedTime(new Date('2026-12-09T20:00:00Z'));
        await page.goto('/');
        await page.getByRole('button', { name: 'Menu' }).waitFor();
        await page.waitForTimeout(1200);
        await steps(page);
        await page.mouse.move(0, 0); // no hover on what was tapped
        await page.waitForTimeout(1200);
        await expect(page).toHaveScreenshot(`${scene}-${size}-${scheme}.png`, {
          animations: 'disabled',
          caret: 'hide',
          maxDiffPixels: 0,
        });
      });
    }
  }
}
