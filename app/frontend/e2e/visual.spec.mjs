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

// A page from the menu: the drawer on a phone, the menu beside the page in a wider window.
const menu = async (p, name) => {
  const button = p.getByRole('button', { name: 'Menu' });
  if (await button.isVisible()) {
    await button.click();
    await p.waitForTimeout(500);
    await p.getByRole('dialog', { name: 'Menu' }).getByRole('button', { name }).first().click();
    return;
  }
  await p.getByRole('navigation', { name: 'Menu' }).getByRole('button', { name }).first().click();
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

// Answers a request of the page itself, for what the demo speaker never says.
const answer = (p, path, body, status = 200) =>
  p.route(`**${path}*`, (route) =>
    route.request().method() === 'GET' ? route.fulfill({ status, json: body }) : route.fallback()
  );

const CRASH = {
  id: 'panic-1',
  kind: 'panic',
  title: 'soundtapd panic: index out of range [6] with length 6',
  body: 'soundtapd stopped and was started again.\n\n- SoundTap 0.1.0\n- Model: ST10\n- Uptime: 3h12m\n\npanic: runtime error: index out of range [6] with length 6',
  url: 'https://github.com/stein155/soundtap/issues/new',
};

// A new alarm on Woonkamer, up to its first step.
const NEW_ALARM = [/^Woonkamer/u, /^Alarms/u, 'Add alarm'];

// Apple's podcast search, which the page asks itself.
const FOUND = [
  ['The Morning', 'Harbour Radio'],
  ['Morning Coffee', 'Two Friends'],
].map(([collectionName, artistName]) => ({
  collectionName,
  artistName,
  feedUrl: `https://podcasts.example/${collectionName.toLowerCase().replace(' ', '-')}`,
}));

const podcast = async (p, name = /^The Morning/u) => {
  await menu(p, /^Podcasts/u);
  await p.getByRole('list', { name: 'Your podcasts' }).getByRole('button', { name }).click();
  await p.getByText('Episodes').waitFor();
};

// What can be done with the first scene, as a keyboard reaches it.
const sceneMenu = async (p) => {
  const more = p.getByRole('button', { name: 'More for Good morning' });
  await more.focus();
  await more.press('Enter');
  await p.waitForTimeout(500);
};

// What each screen takes to reach from the home page.
const SCENES = {
  home: () => Promise.resolve(),
  presets: (p) => tap(p, 'Presets'),
  'home-no-scenes': async (p) => {
    await answer(p, '/api/scenes', { scenes: [] });
    await p.reload();
    await p.getByText(/^One tap starts your music/u).waitFor();
  },
  'scene-new': (p) => tap(p, 'New'),
  'scene-actions': sceneMenu,
  'scene-edit': async (p) => {
    await sceneMenu(p);
    await tap(p, 'Change');
  },
  'scene-what': async (p) => {
    await tap(p, 'New');
    await p.waitForTimeout(500);
    await tap(p, /TuneIn$/u);
  },
  'scene-saved': async (p) => {
    await tap(p, 'New');
    await p.getByRole('textbox', { name: 'Name' }).fill('Breakfast');
    await tap(p, 'Save scene');
    await p.getByText('Scene saved').waitFor();
  },
  'scene-preset': async (p) => {
    await sceneMenu(p);
    await tap(p, 'Put on a preset');
    await p.getByRole('checkbox', { name: /^Preset 3/u }).click();
  },
  'scene-delete': async (p) => {
    await sceneMenu(p);
    await tap(p, 'Delete scene');
  },
  // Kitchen has nothing on 2 yet; the others have the same six.
  'presets-copy': async (p) => {
    await p.request.delete('/api/devices/keuken/api/presets/2');
    await tap(p, 'Presets');
    await tap(p, 'Copy to other speakers');
    await p.getByRole('checkbox', { name: /#2/u }).click();
  },
  speaker: (p) => tap(p, /^Speaker: /u),
  volume: (p) => tap(p, /^Volume /u),
  now: (p) => tap(p, /^Open player: /u),
  // The Group page with a phone that runs the Snapcast app, and a computer that left, under
  // other devices.
  'group-others': async (p) => {
    await p.request.post('/api/demo/others');
    await tap(p, /^Open player: /u);
    await p.waitForTimeout(800);
    await tap(p, 'Group');
    await tap(p, /^Other devices/u);
  },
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
  podcasts: async (p) => {
    await menu(p, /^Podcasts/u);
    await p.getByText('Continue listening').waitFor();
  },
  'podcasts-search': async (p) => {
    await p.route('https://itunes.apple.com/**', (route) =>
      route.fulfill({
        headers: { 'access-control-allow-origin': '*' },
        json: { results: FOUND },
      })
    );
    await menu(p, /^Podcasts/u);
    await p.getByRole('button', { name: 'Search for a podcast' }).click();
    await p.getByLabel('Search for a podcast').fill('morning');
    await p.getByText('Harbour Radio').waitFor();
  },
  'podcasts-none': async (p) => {
    await answer(p, '/api/podcasts', { shows: [], progress: [] });
    await menu(p, /^Podcasts/u);
  },
  podcast: (p) => podcast(p),
  'podcast-now': async (p) => {
    await podcast(p, /^Source Code/u);
    await p.getByText(/^Episode 48/u).click();
    await p.waitForTimeout(500);
    await tap(p, /^Open player: /u);
  },
  // A preset held while an episode plays, as a keyboard holds it: the show goes on it.
  'podcast-preset': async (p) => {
    await podcast(p);
    await p.getByText('A cold start').click();
    await p.waitForTimeout(500);
    await tap(p, 'Presets');
    const preset = p
      .getByRole('dialog', { name: 'Presets & favorites' })
      .getByRole('button', { name: /Radio 2|FIP/u })
      .last();
    await preset.focus();
    await preset.press('Shift+F10');
    await p.getByText(/^Saved on #/u).waitFor();
    await p.waitForTimeout(500);
  },
  recent: (p) => tap(p, 'Recently played'),
  'media-servers': (p) => menu(p, /^Media servers/u),
  'add-speaker-none': async (p) => {
    await answer(p, '/api/stock', []);
    await menu(p, /^Add speaker/u);
    await p.waitForTimeout(500);
    await p.getByRole('button', { name: 'Scan' }).last().click();
    await p.getByText('No SoundTouch speakers found').waitFor();
  },
  // Half of a stereo pair whose partner is gone.
  'speaker-pair-alone': async (p) => {
    await p.route('**/api/channel*', (route) =>
      route.fulfill({
        json: { channel: route.request().url().includes('speaker=') ? 'stereo' : 'left' },
      })
    );
    await tap(p, /^Speaker: /u);
    await p.getByText('Stereo partner not found').first().waitFor();
  },
  settings: (p) => settings(p),
  'settings-speaker': (p) => settings(p, /^Woonkamer/u),
  'settings-sound': (p) => settings(p, /^Woonkamer/u, /^Sound/u),
  'settings-alarms': (p) => settings(p, /^Woonkamer/u, /^Alarms/u),
  'settings-alarm': (p) => settings(p, /^Woonkamer/u, /^Alarms/u, /^7:00/u),
  'settings-alarm-when': (p) => settings(p, ...NEW_ALARM),
  'settings-alarm-what': (p) => settings(p, ...NEW_ALARM, 'Next'),
  'settings-alarm-pick': (p) => settings(p, ...NEW_ALARM, 'Next', /^TuneIn/u),
  'settings-alarm-loud': (p) => settings(p, ...NEW_ALARM, 'Next', 'Next', 'Advanced'),
  'settings-stereo-pair': (p) => settings(p, /^Woonkamer/u, /^Stereo pair/u),
  'settings-wifi': (p) => settings(p, /^Woonkamer/u, /^Wi-Fi/u),
  'settings-updates': (p) => settings(p, /^Woonkamer/u, /^Updates/u),
  'settings-name': (p) => settings(p, /^Woonkamer/u, /^Name/u),
  'settings-wifi-find': async (p) => {
    await settings(p, /^Woonkamer/u, /^Wi-Fi/u, 'Find a network');
    await p.getByText('HomeNet').first().waitFor();
  },
  'settings-wifi-none': async (p) => {
    await p.route('**/api/wifi/scan*', (route) => route.fulfill({ json: { networks: [] } }));
    await settings(p, /^Woonkamer/u, /^Wi-Fi/u, 'Find a network');
    await p.getByText('No Networks Found').waitFor();
  },
  'settings-offline': async (p) => {
    await answer(p, '/api/settings', {}, 503);
    await settings(p, /^Slaapkamer/u);
    await p.getByText('Not responding').waitFor();
  },
  'settings-crash': async (p) => {
    await answer(p, '/api/crash-report', { enabled: true, crash: CRASH });
    await p.route('**/api/settings*', async (route) => {
      const real = await route.fetch();
      await route.fulfill({ json: { ...(await real.json()), crashReports: true } });
    });
    await settings(p, /^Woonkamer/u, 'Report this crash');
  },
  'settings-bluetooth-forget': async (p) => {
    await answer(p, '/api/bluetooth', {
      adapter: true,
      alias: 'Woonkamer',
      powered: true,
      discoverable: false,
      devices: [{ address: 'A', name: 'iPhone', connected: true }],
    });
    await settings(p, /^Woonkamer/u, /^Bluetooth/u, /^Paired devices/u, /iPhone/u);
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
  // One question more before the install on a model SoundTap has not run on yet (ADR 0146).
  'add-untested': async (p) => {
    await menu(p, /^Add speaker/u);
    await p.getByRole('button', { name: 'Scan', exact: true }).click();
    await p.getByRole('button', { name: 'Install · Zolder' }).click();
    await p.getByRole('checkbox').click();
    await p.getByRole('button', { name: 'Install SoundTap', exact: true }).click();
  },
  // And whether it works there, afterwards.
  trial: async (p) => {
    await p.request.post('/api/demo/trial');
    await p.reload();
    await tap(p, 'Keuken · Does SoundTap work?');
  },
  'settings-about': async (p) => {
    await settings(p, /^About SoundTap/u);
    await expect(p.getByRole('link', { name: 'Support SoundTap' })).toHaveAttribute(
      'href',
      'https://github.com/sponsors/stein155'
    );
  },
};

// A phone has the drawer, a smaller window the rail of icons, a wide one the sidebar.
const SIZES = {
  phone: { width: 390, height: 844 },
  rail: { width: 960, height: 720 },
  desktop: { width: 1280, height: 800 },
};

// Which scenes each size takes: the desktop layout differs from the phone's in the home page
// and its layers, and the rail only in the menu beside the page. The untested model's questions
// are the same sheets at every size.
const PHONE_ONLY = ['menu', 'add-untested', 'trial'];
const takes = (size, scene) => {
  if (size === 'phone') return true;
  if (size === 'rail') return scene === 'home' || scene === 'spotify';
  return !PHONE_ONLY.includes(scene) && !scene.startsWith('settings-');
};

for (const scheme of ['light', 'dark']) {
  for (const [size, viewport] of Object.entries(SIZES)) {
    for (const [scene, steps] of Object.entries(SCENES)) {
      if (!takes(size, scene)) continue;
      test(`${scene} ${size} ${scheme}`, async ({ page }) => {
        await page.setViewportSize(viewport);
        await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
        // The demo's recent stations stopped on fixed days: "1 month ago" must not drift.
        await page.clock.setFixedTime(new Date('2026-12-09T20:00:00Z'));
        await page.goto('/');
        await page.getByRole('banner').first().waitFor();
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
