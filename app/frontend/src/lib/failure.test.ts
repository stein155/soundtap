// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeAll, describe, it, expect } from 'vitest';
import { failureText, refused, statusOf } from './failure';
import { httpError } from './api/http';
import { loadLanguage, makeT } from './i18n';

const answer = (status: number, body: unknown) => httpError(status, JSON.stringify(body), 'POST');

beforeAll(async () => loadLanguage('nl'));

// Users see a translated message; a refusal the user can act on adds its reason, said by
// the code of the speaker's answer, never in the speaker's English.
describe('failureText', () => {
  it('adds the translated reason of a code', () => {
    const err = answer(403, {
      error: 'press a button on the device to confirm',
      code: 'not_confirmed',
    });
    expect(failureText(err, 'Kon niet verbinden.', makeT('nl'))).toBe(
      'Kon niet verbinden. (niemand hield op tijd een knop van de speaker ingedrukt)'
    );
    expect(failureText(err, 'Couldn’t save', makeT('en'))).toBe(
      'Couldn’t save (nobody held a button on the speaker in time)'
    );
  });

  it('says what was wrong with a refused setting by its reason', () => {
    const refusal = (reason: string) =>
      answer(400, { error: 'invalid name', code: 'invalid_request', reason });
    expect(failureText(refusal('name_too_long'), 'Couldn’t save', makeT('en'))).toBe(
      'Couldn’t save (the name is longer than the speaker takes)'
    );
    expect(failureText(refusal('timezone_unknown'), 'Opslaan mislukt', makeT('nl'))).toBe(
      'Opslaan mislukt (de speaker kent die tijdzone niet)'
    );
    // A reason from a newer speaker leaves the code's text.
    expect(failureText(refusal('name_rude'), 'Couldn’t save', makeT('en'))).toBe(
      'Couldn’t save (the speaker did not accept what was entered)'
    );
  });

  it('says busy, validation, not found and unavailable in the page language', () => {
    const t = makeT('nl');
    expect(failureText(answer(409, { error: 'x', code: 'busy' }), 'Mislukt.', t)).toBe(
      'Mislukt. (de speaker is bezig met een andere taak)'
    );
    expect(failureText(answer(400, { error: 'x', code: 'invalid_request' }), 'Mislukt.', t)).toBe(
      'Mislukt. (de speaker accepteerde wat er is ingevuld niet)'
    );
    expect(failureText(answer(404, { error: 'x', code: 'not_found' }), 'Mislukt.', t)).toBe(
      'Mislukt. (de speaker kon het niet vinden)'
    );
    expect(failureText(answer(503, { error: 'x', code: 'unavailable' }), 'Mislukt.', t)).toBe(
      'Mislukt. (nu niet beschikbaar op de speaker)'
    );
  });

  it('says an install waits for the running firmware’s confirmation', () => {
    const err = answer(409, { error: 'x', code: 'boot_unconfirmed' });
    expect(failureText(err, 'Bijwerken mislukt.', makeT('nl'))).toBe(
      'Bijwerken mislukt. (de speaker controleert de laatste update nog)'
    );
    expect(failureText(err, 'Update failed.', makeT('en'))).toBe(
      'Update failed. (the speaker is still checking its last update)'
    );
  });

  it('never shows the speaker’s English', () => {
    const t = makeT('nl');
    // An older speaker sends no code; a newer one may send one this page does not know.
    expect(
      failureText(answer(400, { error: 'WPA password must be 8..63 bytes' }), 'Mislukt.', t)
    ).toBe('Mislukt.');
    expect(failureText(answer(409, { error: 'x', code: 'brand_new' }), 'Mislukt.', t)).toBe(
      'Mislukt.'
    );
  });

  it('keeps outages and failures inside the speaker to the translated text', () => {
    const t = makeT('nl');
    expect(failureText(new Error('App upload timed out.'), 'Installatie mislukt.', t)).toBe(
      'Installatie mislukt.'
    );
    expect(
      failureText(answer(500, { error: 'set wifi failed', code: 'internal' }), 'Mislukt.', t)
    ).toBe('Mislukt.');
    expect(failureText(answer(502, { error: 'x', code: 'upstream_failed' }), 'Mislukt.', t)).toBe(
      'Mislukt.'
    );
  });
});

// A refusal is the speaker's own 4xx answer; an outage, a timeout or a status that is not
// a number says nothing about what the speaker wants.
describe('refused', () => {
  it('is a 4xx answer and nothing else', () => {
    expect(refused(answer(404, { error: 'x' }))).toBe(true);
    expect(refused(answer(409, { error: 'x', code: 'busy' }))).toBe(true);
    expect(refused(answer(500, { error: 'x' }))).toBe(false);
    expect(refused(new TypeError('Failed to fetch'))).toBe(false);
    expect(refused({ status: '404' })).toBe(false);
    expect(statusOf(answer(400, { error: 'x' }))).toBe(400);
    expect(statusOf({ status: '400' })).toBeUndefined();
  });
});

describe('httpError', () => {
  it('keeps the message, the status and the code', () => {
    const err = answer(409, { error: 'another firmware operation is in progress', code: 'busy' });
    expect(err.message).toBe('another firmware operation is in progress');
    expect(err.status).toBe(409);
    expect(err.code).toBe('busy');
  });

  it('falls back to the body when it is not the error shape', () => {
    const err = httpError(502, 'Bad Gateway', 'POST /api/firmware');
    expect(err.message).toBe('Bad Gateway');
    expect(err.code).toBeUndefined();
  });
});
