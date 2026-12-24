// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Switching the page to another speaker in the household, and its volume slider.
import { demoState, expect, openHome, test } from './demo.mjs';

test('switches to another speaker and shows what it plays', async ({ page }) => {
  await openHome(page);
  await expect(page.getByText('Radio Paradise').first()).toBeVisible();

  // The speakers sheet: a tap on another speaker makes it the one this page controls.
  await page.getByRole('button', { name: 'Speaker: Woonkamer' }).click();
  await page.getByRole('radio', { name: /Keuken/u }).click();
  await page.getByRole('button', { name: 'Volume Keuken' }).click();
  await expect(page.getByRole('slider', { name: 'Volume' }).first()).toHaveAttribute(
    'aria-valuenow',
    '18'
  );
  await page.keyboard.press('Escape');

  await expect(page.getByRole('button', { name: 'Speaker: Keuken' })).toBeVisible();
  await expect(page.getByText('Jazz24').first()).toBeVisible();
  await expect(page.getByText('Radio Paradise')).toHaveCount(0);

  // The pick holds across a reload of the page.
  await page.reload();
  await expect(page.getByRole('button', { name: 'Speaker: Keuken' })).toBeVisible();
});

test('a volume slider sets the speaker’s volume', async ({ page, request }) => {
  await openHome(page);
  await page.getByRole('button', { name: 'Volume Woonkamer' }).click();
  const slider = page.getByRole('slider', { name: 'Volume' }).first();
  await expect(slider).toHaveAttribute('aria-valuenow', '28');

  // By keyboard, a step of 1 at a time.
  await slider.focus();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowRight');
  await expect(slider).toHaveAttribute('aria-valuenow', '31');
  await expect.poll(async () => (await demoState(request)).volumes.woonkamer).toBe(31);

  // By pointer: a tap halfway along the track. The locator's click waits for the track to
  // stand still: the sheet slides in for 350 ms, and a point measured during that slide
  // missed the track once the sheet had arrived, so the tap set nothing.
  const track = page
    .getByRole('group', { name: 'Volume', exact: true })
    .filter({ visible: true })
    .first()
    .getByTestId('volume-track');
  await track.click();
  await expect
    .poll(async () => (await demoState(request)).volumes.woonkamer)
    .toBeGreaterThanOrEqual(44);
  const set = (await demoState(request)).volumes.woonkamer;
  expect(set).toBeLessThanOrEqual(56);
  await expect(slider).toHaveAttribute('aria-valuenow', String(set));

  // Another room's volume is its own.
  expect((await demoState(request)).volumes.keuken).toBe(18);
});

test('copies the presets to another speaker, and puts them back', async ({ page, request }) => {
  // Keuken has another station on 1 and nothing on 2; Slaapkamer has the same six.
  const keuken = '/api/devices/keuken/api/presets';
  const names = async () => (await (await request.get(keuken)).json()).map((p) => p.name);
  const nts = { stationId: 's8', source: 'TUNEIN', name: 'NTS 1', logo: '' };
  await openHome(page);
  await request.put(`${keuken}/1`, { data: nts });
  await request.delete(`${keuken}/2`);

  await page.getByRole('button', { name: 'Presets' }).click();
  await page.getByRole('button', { name: 'Copy to other speakers' }).click();
  const sheet = page.getByRole('dialog', { name: 'Copy presets' });
  await expect(sheet.getByRole('checkbox', { name: /Slaapkamer/u })).toBeDisabled();
  await sheet.getByRole('checkbox', { name: /Keuken.*#1, #2/u }).click();
  await sheet.getByRole('button', { name: 'Copy', exact: true }).click();

  await expect(sheet.getByText('Copied: #1, #2')).toBeVisible();
  expect((await names()).slice(0, 2)).toEqual(['Radio Paradise', 'KEXP 90.3 FM']);

  await sheet.getByRole('button', { name: 'Undo Keuken' }).click();
  await expect(sheet.getByText('Put back: #1, #2')).toBeVisible();
  expect((await names()).slice(0, 2)).toEqual(['NTS 1', 'NPO Radio 2']);

  // Undo went away with the focus on it: Tab goes on in the sheet, not in the page behind.
  await page.keyboard.press('Tab');
  await expect(sheet.locator(':focus')).toHaveCount(1);
});

test('keeps the speaker used last when another one takes over the address', async ({
  page,
  request,
}) => {
  await openHome(page);
  // Woonkamer serves the page too: choosing that one is a choice like any other.
  await page.getByRole('button', { name: 'Speaker: Woonkamer' }).click();
  await page.getByRole('radio', { name: /Woonkamer/u }).click();
  await request.post('/api/demo/serve/keuken');
  await page.reload();
  await expect(page.getByRole('button', { name: 'Speaker: Woonkamer' })).toBeVisible();
  await expect(page.getByText('Radio Paradise').first()).toBeVisible();

  // What it is asked now reaches Woonkamer, not the speaker that answers.
  await page.getByRole('button', { name: 'Volume Woonkamer' }).click();
  await page.getByRole('slider', { name: 'Volume' }).first().focus();
  await page.keyboard.press('ArrowRight');
  await expect.poll(async () => (await demoState(request)).volumes.woonkamer).toBe(29);
  expect((await demoState(request)).volumes.keuken).toBe(18);
});

test('shows another speaker while the one used last is unplugged', async ({ page, request }) => {
  await request.post('/api/demo/serve/keuken');
  await request.post('/api/demo/unplug/woonkamer');
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'Speaker: Keuken' })).toBeVisible();
  await request.post('/api/demo/unplug/woonkamer');
  await page.reload();
  await expect(page.getByRole('button', { name: 'Speaker: Woonkamer' })).toBeVisible();
});
