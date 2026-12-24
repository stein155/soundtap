// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What the end-to-end tests share: a demo speaker put back as it started before every test,
// and its remote control (/api/demo/*, see docs/tools/demo-server.mjs).
import { test as base, expect } from '@playwright/test';

export { expect };

export const test = base.extend({
  page: async ({ page, request }, use) => {
    await request.post('/api/demo/reset');
    // Woonkamer is the speaker used last, unless a test starts without one.
    await page.addInitScript(() => {
      if (localStorage.getItem('soundtap.device') === null)
        localStorage.setItem('soundtap.device', 'woonkamer');
    });
    await use(page);
  },
});

// What the page has sent the demo speaker: volumes, names, the Wi-Fi it joined.
export async function demoState(request) {
  return (await request.get('/api/demo/state')).json();
}

// The home page, once it has found the speaker used last.
export async function openHome(page) {
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'Speaker: Woonkamer' })).toBeVisible();
}

// Waits until an element stands still: a layer slides in with React Native's Animated,
// which the page's animation list does not show, so its box is read until two readings
// a frame apart agree.
export async function settled(locator) {
  let last = null;
  await expect
    .poll(
      async () => {
        const box = JSON.stringify(await locator.boundingBox());
        const still = box === last;
        last = box;
        return still;
      },
      { intervals: [50, 50, 100] }
    )
    .toBe(true);
}

// Woonkamer's own settings, from its ··· in the speakers sheet, its Updates page and the
// update it offers, started after the one question.
export async function updateWoonkamer(page) {
  await page.getByRole('button', { name: 'Speaker: Woonkamer' }).click();
  await page
    .getByRole('dialog', { name: 'Speakers' })
    .getByRole('button', { name: 'More for Woonkamer' })
    .click();
  await page
    .getByRole('dialog', { name: 'Woonkamer' })
    .getByRole('button', { name: 'Settings' })
    .click();
  await page.getByRole('button', { name: /^Updates/u }).click();
  const card = page.getByRole('region', { name: 'SoundTap 0.2.0' });
  await card.getByRole('button', { name: 'Update' }).click();
  await page.getByRole('dialog', { name: 'Update' }).getByRole('button', { name: 'Start' }).click();
}
