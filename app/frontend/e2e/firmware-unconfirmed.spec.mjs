// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// An update file uploaded but not confirmed on the speaker: the speaker refuses it before it
// has read the file and closes the connection, which Safari reports as a lost connection. The
// page still says that nobody held a button in time.
import { rm, writeFile } from 'node:fs/promises';
import { expect, openHome, test } from './demo.mjs';

test('an install nobody confirms on the speaker says so', async ({ page, request }, info) => {
  // The speaker's whole window for the press, a minute.
  test.setTimeout(120000);
  // Larger than what the connection takes in before the speaker reads it, as a real package.
  const file = info.outputPath('unconfirmed.stu');
  await writeFile(file, Buffer.alloc(73 * 1000 * 1000));
  // Gone after the test, failed or not: CI keeps what a failed test leaves.
  try {
    await request.post('/api/demo/offer-update');
    await request.post('/api/demo/no-press');
    await openHome(page);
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
    await page.getByRole('button', { name: /^Upload a file/u }).click();
    await page.locator('input[type=file]').first().setInputFiles(file);
    await expect(page.getByText('Compatible with this speaker.')).toBeVisible();

    await page.getByRole('button', { name: 'Install firmware' }).click();
    await page.getByRole('button', { name: 'Yes, install' }).click();
    await expect(page.getByRole('alert')).toContainText(
      'Firmware install failed. (nobody held a button on the speaker in time)',
      { timeout: 75000 }
    );
  } finally {
    await rm(file);
  }
});
