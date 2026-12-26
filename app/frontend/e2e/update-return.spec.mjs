// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { expect, openHome, test, updateWoonkamer } from './demo.mjs';

test('a room is usable after a background update without reloading', async ({ page, request }) => {
  await request.post('/api/demo/offer-update');
  await openHome(page);
  let restarting = false;
  await page.route('**/api/core-update', async (route) => {
    restarting = true;
    await route.fulfill({ json: { installed: true, restarting: true } });
  });
  await page.route('**/api/version', async (route) => {
    if (!restarting) return route.continue();
    return route.fulfill({ status: 503 });
  });
  await updateWoonkamer(page);
  const screen = page.getByRole('alertdialog', { name: 'The speaker is updating itself' });
  await screen.getByRole('button', { name: 'Close' }).click();
  const volume = page.getByRole('button', { name: 'Volume Woonkamer' });
  await expect(volume).toBeDisabled();

  await page.waitForResponse(
    (response) => response.url().endsWith('/api/version') && response.status() === 503
  );
  await page.route('**/api/version', (route) =>
    route.fulfill({ json: { version: '0.2.0', os: '0.2.0', api: 1, updatable: true } })
  );
  await expect(volume).toBeEnabled();
  // No notice says that the update has finished.
  await expect(page.getByRole('button', { name: /^Update · Woonkamer/u })).toHaveCount(0);
  await page.getByRole('button', { name: 'Speaker: Woonkamer' }).click();
  const row = page.getByRole('radio', { name: /Woonkamer/u });
  await expect(row).toBeVisible();
  await expect(row).not.toContainText('Updating');
});
