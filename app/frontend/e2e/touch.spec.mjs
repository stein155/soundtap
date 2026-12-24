// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A finger in WebKit, as on an iPhone in Safari (playwright.config.mjs runs this file there
// only): a tap on a volume bar nudges the level towards it and never jumps, holding a preset
// stores what plays instead of playing it, a sheet follows a pull down and closes, and the
// equalizer bars of a playing speaker move.
// Playwright's finger only taps, so a hold and a pull are touch events sent by hand, from
// the element under the point, as WebKit sends them.
/* global CSS, document, window */
import { demoState, expect, openHome, settled, test } from './demo.mjs';

const button = (page, name) => page.getByRole('button', { name }).filter({ visible: true }).first();

// One finger's events, one at each point, as WebKit sends them; the target is where it went
// down. WebKit builds no Touch from script, so each is a plain event with the lists a touch
// event carries. Whether the page kept the last one from the browser (preventDefault).
async function touch(page, type, x, ...ys) {
  return page.evaluate(
    ([kind, cx, cys]) => {
      if (kind === 'touchstart') window.fingerOn = document.elementFromPoint(cx, cys[0]);
      const target = window.fingerOn;
      return cys
        .map((cy) => {
          const t = {
            identifier: 1,
            target,
            clientX: cx,
            clientY: cy,
            pageX: cx,
            pageY: cy,
            screenX: cx,
            screenY: cy,
          };
          const on = kind === 'touchend' ? [] : [t];
          const e = new Event(kind, { bubbles: true, cancelable: true, composed: true });
          Object.assign(e, { touches: on, targetTouches: on, changedTouches: [t] });
          target.dispatchEvent(e);
          return e.defaultPrevented;
        })
        .at(-1);
    },
    [type, x, ys]
  );
}

// A tap as the bar sees it: a touch pointer down and up at one point. (Playwright's finger
// in WebKit lands on the page itself, not on what is under it.)
async function tap(locator, clientX, clientY) {
  const at = { pointerId: 2, pointerType: 'touch', isPrimary: true, clientX, clientY };
  await locator.dispatchEvent('pointerdown', { ...at, buttons: 1 });
  await locator.dispatchEvent('pointerup', at);
}

async function middle(locator) {
  await settled(locator);
  const b = await locator.boundingBox();
  return { x: b.x + b.width / 2, y: b.y + b.height / 2, b };
}

test('the page knows it is under a finger', async ({ page }) => {
  await openHome(page);
  expect(await page.evaluate(() => window.matchMedia('(pointer: coarse)').matches)).toBe(true);
});

test('a tap on the volume bar nudges the level towards it, a step at most', async ({
  page,
  request,
}) => {
  await openHome(page);
  await button(page, 'Volume Woonkamer').click();
  const group = page.getByRole('group', { name: 'Volume', exact: true }).filter({ visible: true });
  const slider = group.first().getByRole('slider');
  await expect(slider).toHaveAttribute('aria-valuenow', '28');
  const track = group.first().getByTestId('volume-track');
  const { y, b } = await middle(track);

  // Near the far end: 28 goes to 38, not to 95.
  await tap(track, b.x + b.width * 0.95, y);
  await expect(slider).toHaveAttribute('aria-valuenow', '38');
  await expect.poll(async () => (await demoState(request)).volumes.woonkamer).toBe(38);

  // Just past the knob: no further than where the finger was.
  await tap(track, b.x + b.width * 0.41, y);
  await expect(slider).toHaveAttribute('aria-valuenow', '41');
});

test('holding a preset stores what plays and does not play it', async ({ page }) => {
  await openHome(page);
  await button(page, 'Presets').click();
  // A paused frame during the entrance can leave the row over a different preset's final position.
  const sheet = page.getByRole('dialog').filter({ visible: true });
  await expect(sheet).toBeInViewport({ ratio: 1 });
  const row = page.getByRole('listitem').filter({ visible: true }).nth(1).getByRole('button');
  const { x, y } = await middle(row);
  const sent = [];
  page.on('request', (r) => {
    if (r.method() !== 'GET') sent.push(`${r.method()} ${new URL(r.url()).pathname}`);
  });
  // It keeps iOS's menu for a picture or a link away, where the browser has that menu.
  const callout = await row.evaluate((el) =>
    CSS.supports('-webkit-touch-callout', 'none')
      ? window.getComputedStyle(el).getPropertyValue('-webkit-touch-callout')
      : 'none'
  );
  expect(callout).toBe('none');
  await touch(page, 'touchstart', x, y);
  await page.waitForTimeout(900);
  await touch(page, 'touchend', x, y);
  await expect.poll(() => sent).toContain('PUT /api/devices/woonkamer/api/presets/2');
  expect(sent.filter((s) => s.includes('/api/play'))).toEqual([]);
});

test('a sheet follows a pull down and closes', async ({ page }) => {
  await openHome(page);
  await button(page, 'Presets').click();
  const sheet = page.getByRole('dialog').filter({ visible: true });
  const heading = sheet.getByRole('heading').first();
  const { x, y } = await middle(heading);
  await touch(page, 'touchstart', x, y);
  // The move toward closing is the page's: the list under it must not scroll along.
  expect(await touch(page, 'touchmove', x, y + 12)).toBe(true);
  await touch(page, 'touchmove', x, y + 40, y + 80, y + 120, y + 160, y + 200, y + 240, y + 280);
  await touch(page, 'touchend', x, y + 280);
  await expect(sheet).toHaveCount(0);
});

test('a playing speaker’s bars move', async ({ page }) => {
  await openHome(page);
  await button(page, /^Speaker: /u).click();
  await expect(page.getByRole('dialog', { name: 'Speakers' })).toBeVisible();
  // With motion allowed (this project asks for no less), the bars run their animations.
  await expect
    .poll(() =>
      page.evaluate(
        () =>
          document
            .querySelector('[role="dialog"]')
            .getAnimations({ subtree: true })
            .filter((a) => a.playState === 'running').length
      )
    )
    .toBeGreaterThan(0);
});
