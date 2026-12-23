// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Add speaker on a phone-sized page: the consent and the button on the confirm screen stay
// clear of the player and speaker bars docked at the bottom, also when the page scrolls. The demo speaker has no search of its own,
// so the search's answer is given here.
import { expect, openHome, test } from './demo.mjs';

test('the confirm screen keeps its button above the docked bars', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 740 });
  await page.route('**/api/stock', (route) =>
    route.fulfill({
      json: [
        {
          name: 'Zolder',
          type: 'SoundTouch Wireless Link Adapter',
          deviceID: 'A0F6FD000001',
          ip: '192.0.2.2',
        },
      ],
    })
  );
  await openHome(page);
  await page.getByRole('button', { name: 'Menu' }).click();
  await page.getByText('Add speaker', { exact: true }).last().click();
  // No presets on this page, and no search before the press on Scan.
  await expect(page.getByRole('banner').getByRole('button')).toHaveCount(1);
  await page.getByRole('button', { name: 'Scan', exact: true }).click();
  await page.getByRole('button', { name: 'Install · Zolder' }).click();
  const install = page.getByRole('button', { name: 'Install SoundTap', exact: true });
  const bars = page
    .getByText('Pick something to play')
    .or(page.getByText('Radio Paradise'))
    .first();
  await expect(install).toBeVisible();
  const button = await install.boundingBox();
  const bar = await bars.boundingBox();
  expect(button && bar && button.y + button.height <= bar.y).toBe(true);
  // What the button waits for is in sight with it, and Back leads to the list.
  await expect(page.getByRole('checkbox')).toBeInViewport({ ratio: 1 });
  await page.getByRole('button', { name: 'Back', exact: true }).last().click();
  await expect(page.getByRole('button', { name: 'Install · Zolder' })).toBeVisible();
});
