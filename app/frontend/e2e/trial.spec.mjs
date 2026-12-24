// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A model SoundTap was not tested on (ADR 0146): one more question before the install, and
// afterwards the owner's answer whether it works, also when another speaker serves the page.
import { demoState, expect, openHome, test } from './demo.mjs';

const NOTICE = 'Keuken · Does SoundTap work?';
const question = (page) => page.getByRole('dialog', { name: 'Does SoundTap work?' });

// Keuken waits for its answer; Woonkamer serves the page.
async function askAboutKeuken(page, request) {
  await request.post('/api/demo/trial');
  await openHome(page);
  await page.getByRole('button', { name: NOTICE }).click();
  await expect(question(page)).toContainText('Keuken goes back by itself in 23 hours');
}

async function goBack(page) {
  await question(page).getByRole('button', { name: 'It doesn’t work, go back' }).click();
  const sure = page.getByRole('dialog', { name: 'Go back to the previous software?' });
  await expect(sure).toContainText('Keuken restarts with the software it had before');
  await sure.getByRole('button', { name: 'Go back', exact: true }).click();
}

test('installs on an untested model after one more question, then asks whether it works', async ({
  page,
  request,
}) => {
  await openHome(page);
  await page.getByRole('button', { name: 'Menu' }).click();
  await page.getByText('Add speaker', { exact: true }).last().click();
  await page.getByRole('button', { name: 'Scan', exact: true }).click();
  await expect(page.getByText('Not tested on this model yet')).toBeVisible();
  await page.getByRole('button', { name: 'Install · Zolder' }).click();
  await page.getByRole('checkbox').click();
  const install = page.getByRole('button', { name: 'Install SoundTap', exact: true });
  await install.click();
  const sure = page.getByRole('dialog', { name: 'Not tested on this model yet' });
  await expect(sure).toContainText('Without an answer within 24 hours');
  await sure.getByRole('button', { name: 'Cancel' }).click();
  await expect(sure).toBeHidden();
  expect((await demoState(request)).installs).toEqual([]);

  await install.click();
  await sure.getByRole('button', { name: 'Install anyway' }).click();
  await expect(page.getByText('SoundTap then asks whether sound and network work.')).toBeVisible({
    timeout: 20000,
  });
  expect((await demoState(request)).installs).toEqual([{ confirm: true, untested: true }]);
  // The question opens by itself on the speaker SoundTap was just put on.
  await page.getByRole('button', { name: 'Go to Zolder' }).click();
  await expect(question(page)).toContainText('Do you hear sound from Zolder', { timeout: 40000 });
});

test('keeps SoundTap once its owner heard the test sound', async ({ page, request }) => {
  await askAboutKeuken(page, request);
  await question(page).getByRole('button', { name: 'Play test sound' }).click();
  await expect.poll(async () => (await demoState(request)).sounds).toEqual(['keuken']);
  await question(page).getByRole('button', { name: 'It works, keep SoundTap' }).click();
  await expect(question(page)).toBeHidden();
  await expect(page.getByText('SoundTap stays on Keuken')).toBeVisible();
  await expect(page.getByRole('button', { name: NOTICE })).toBeHidden();
  expect((await demoState(request)).trials).toEqual([]);
});

test('goes back after a held key, and the speaker leaves the list', async ({ page, request }) => {
  await askAboutKeuken(page, request);
  await goBack(page);
  // In the sheet and nowhere else. The click is only tried out: visible says nothing about what
  // lies over it.
  await question(page).getByText('Hold a button on the speaker').click({ trial: true });
  await expect(page.getByText('Hold a button on the speaker')).toHaveCount(1);
  await expect(question(page)).toContainText('Keuken is going back');
  await question(page).getByRole('button', { name: 'Choose another speaker' }).click();
  const speakers = page.getByRole('dialog', { name: 'Speakers' });
  await expect(speakers.getByRole('radio', { name: /Slaapkamer/u })).toBeVisible();
  await expect(speakers.getByRole('radio', { name: /Keuken/u })).toBeHidden({ timeout: 30000 });
});

test('tells the way back without a key when none was held', async ({ page, request }) => {
  await request.post('/api/demo/no-press');
  await askAboutKeuken(page, request);
  await goBack(page);
  await expect(question(page).getByRole('alert')).toContainText('nobody held a button');
  await expect(question(page)).toContainText('leave the question unanswered: Keuken goes back');
  expect((await demoState(request)).trials).toEqual(['keuken']);
});

test('an update waits for the answer and points to the question', async ({ page, request }) => {
  await request.post('/api/demo/trial');
  await request.post('/api/demo/offer-update');
  await openHome(page);
  await page.getByRole('button', { name: 'Speaker: Woonkamer' }).click();
  await page
    .getByRole('dialog', { name: 'Speakers' })
    .getByRole('button', { name: 'More for Keuken' })
    .click();
  await page
    .getByRole('dialog', { name: 'Keuken' })
    .getByRole('button', { name: 'Settings' })
    .click();
  await expect(page.getByText('SoundTap has not been tested on this model yet.')).toBeVisible();
  await page.getByRole('button', { name: /^Updates/u }).click();
  await expect(page.getByText(/^Updates wait until you say/u)).toBeVisible();
  const card = page.getByRole('region', { name: 'SoundTap 0.2.0' });
  await expect(card).toBeVisible();
  await expect(card.getByRole('button', { name: 'Update' })).toBeHidden();
  await page.getByRole('button', { name: 'Answer', exact: true }).last().click();
  await expect(question(page)).toBeVisible();
});
