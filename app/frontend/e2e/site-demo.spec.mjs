// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The website's demo (docs/tools/build-demo.mjs): this web UI with its speakers in the page.
// It plays what is pressed, and asks no server for anything but its own files.
import { test, expect } from '@playwright/test';

const DEMO = 'http://127.0.0.1:8081/demo/index.html';

test('the demo plays a preset and asks no server for it', async ({ page }) => {
  const asked = [];
  page.on('request', (r) => asked.push(r.url()));
  const failed = [];
  page.on('response', (r) => r.status() >= 400 && failed.push(r.url()));
  page.on('pageerror', (e) => failed.push(e.message));

  await page.goto(`${DEMO}?lang=nl&rooms=Woonkamer,Keuken,Slaapkamer,TV`);
  await page.getByRole('button', { name: 'Speaker: Woonkamer' }).click();
  await expect(page.getByRole('dialog', { name: 'Speakers' })).toContainText('Slaapkamer');
  await page.keyboard.press('Escape');

  await page.getByRole('button', { name: 'Presets', exact: true }).click();
  await page
    .getByRole('button', { name: /NPO Radio 2/u })
    .first()
    .click();
  await page.keyboard.press('Escape');
  // The bar at the foot, which opens the player.
  await expect(page.getByRole('button', { name: /: NPO Radio 2(?:, |$)/u })).toBeVisible();

  const elsewhere = asked.filter(
    (u) => !u.startsWith(new URL('.', DEMO).href) && !u.startsWith('data:')
  );
  expect(elsewhere).toEqual([]);
  expect(failed).toEqual([]);
});

test('the demo keeps the volume it is given and stops', async ({ page }) => {
  await page.goto(`${DEMO}?lang=nl&rooms=Woonkamer,Keuken,Slaapkamer,TV`);
  await page.getByRole('button', { name: 'Volume van Woonkamer' }).click();
  const slider = page.getByRole('slider', { name: 'Volume' }).first();
  await expect(slider).toHaveAttribute('aria-valuenow', '28');
  await slider.focus();
  await page.keyboard.press('ArrowRight');
  await expect(slider).toHaveAttribute('aria-valuenow', '29');
  await page.keyboard.press('Escape');

  const stop = page.getByRole('button', { name: 'Stop · Woonkamer' });
  await stop.click();
  await expect(stop).toHaveCount(0);
});

test('the demo sends the API reference, which only a speaker has, to the site’s page', async ({
  page,
}) => {
  await page.goto(DEMO);
  // Settings from the menu: the drawer on a phone, the menu beside the page in a wider window.
  const drawer = page.getByRole('button', { name: 'Menu' });
  if (await drawer.isVisible()) await drawer.click();
  await page
    .getByRole('dialog', { name: 'Menu' })
    .or(page.getByRole('navigation', { name: 'Menu' }))
    .getByRole('button', { name: /^Settings/u })
    .first()
    .click();
  await page
    .getByRole('button', { name: /^Integrations/u })
    .last()
    .click();
  const link = page.getByRole('link', { name: /SoundTap API/u });
  const [opened] = await Promise.all([page.waitForEvent('popup'), link.click()]);
  await opened.waitForURL(new URL('../owners/api-stability/', DEMO).href);
});

test('the demo opens in English rooms by itself', async ({ page }) => {
  await page.goto(DEMO);
  await expect(page.getByRole('button', { name: 'Speaker: Living room' })).toBeVisible();
});

test('in the landing page’s phone the demo keeps clear of the camera', async ({ page }) => {
  // An empty page of the demo's own server, for the frame to be in.
  await page.route('**/frame.html', (r) =>
    r.fulfill({
      contentType: 'text/html',
      body: `<iframe src="${DEMO}" width="348" height="756" style="border:0"></iframe>`,
    })
  );
  await page.goto(new URL('frame.html', DEMO).href);
  const frame = await page.locator('iframe').boundingBox();
  const presets = page.frameLocator('iframe').getByRole('button', { name: 'Presets', exact: true });
  const box = await presets.boundingBox();
  expect(box.y - frame.y).toBeGreaterThanOrEqual(44);
});
