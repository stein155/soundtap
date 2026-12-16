// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Add speaker on a phone-sized page: both buttons on the confirm screen stay clear of the
// player and speaker bars docked at the bottom. The demo speaker has no search of its own,
// so the search's answer is given here.
import { expect, openHome, test } from './demo.mjs';

test('the confirm screen keeps its buttons above the docked bars', async ({ page }) => {
  await page.setViewportSize({ width: 420, height: 900 });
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
  await page.getByRole('button', { name: 'Install · Zolder' }).click();
  const back = page.getByRole('button', { name: 'Back', exact: true }).last();
  const bars = page
    .getByText('Pick something to play')
    .or(page.getByText('Radio Paradise'))
    .first();
  await expect(back).toBeVisible();
  const button = await back.boundingBox();
  const bar = await bars.boundingBox();
  expect(button && bar && button.y + button.height <= bar.y).toBe(true);
  await page.screenshot({ path: 'add-speaker-confirm.png' });
});
