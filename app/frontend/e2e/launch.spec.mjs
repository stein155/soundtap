// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// index.html's launch screen: the mark and wordmark show before any script has run, in the
// system's colour scheme, and leave once the app has drawn its first frame. A script that
// failed to load is tried again without a reload by hand, which a home-screen app has no
// button for.
/* global getComputedStyle, document */
import { expect, openHome, test } from './demo.mjs';

test('the launch screen shows before the scripts load', async ({ page }) => {
  await page.route('**/assets/*.js', (route) => route.abort());
  await page.goto('/');
  const launch = page.locator('#launch');
  await expect(launch).toBeVisible();
  expect(await launch.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(
    'rgb(249, 249, 249)'
  );
});

test('the launch screen follows a dark system', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.route('**/assets/*.js', (route) => route.abort());
  await page.goto('/');
  expect(await page.locator('#launch').evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(
    'rgb(18, 18, 18)'
  );
});

test('the launch screen leaves once the app is drawn', async ({ page }) => {
  await openHome(page);
  await expect(page.locator('#launch')).toHaveCount(0);
  expect(
    await page.evaluate(() => document.getElementById('root')?.childElementCount)
  ).toBeGreaterThan(0);
});

test('the app opens after its script failed to load once', async ({ page }) => {
  let failed = false;
  await page.route('**/assets/index-*.js', (route) => {
    if (failed) return route.fallback();
    failed = true;
    return route.abort('connectionreset');
  });
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'Speaker: Woonkamer' })).toBeVisible({
    timeout: 15000,
  });
  expect(failed).toBe(true);
});

test('the app opens once the speaker is back, after its script failed', async ({ page }) => {
  let failed = false;
  let away = false;
  await page.route('**/assets/index-*.js', (route) => {
    if (failed) return route.fallback();
    failed = true;
    away = true;
    setTimeout(() => {
      away = false;
    }, 7000);
    return route.abort('connectionreset');
  });
  // The page itself does not answer either while the speaker is away.
  await page.route(/\/$/u, (route) => (away ? route.abort('connectionrefused') : route.fallback()));
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'Speaker: Woonkamer' })).toBeVisible({
    timeout: 20000,
  });
});
