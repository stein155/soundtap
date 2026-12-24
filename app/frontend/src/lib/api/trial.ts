// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { refused } from '../failure';
import type { Trial } from '../types';
import { getJSON, send } from './http';

const NONE: Trial = { active: false, secondsLeft: 0 };

// Whether a speaker waits for its owner's word that SoundTap works on it (ADR 0146), and how
// long it still does. A speaker from before the question does not know the route and has none to
// ask; null when the speaker did not answer.
export async function getTrial(speaker?: string): Promise<Trial | null> {
  try {
    return await getJSON<Trial>('/api/trial', speaker);
  } catch (err) {
    return refused(err) ? NONE : null;
  }
}

// Sound and network work: SoundTap stays, and the question does not come back. Whether this start
// is confirmed too: where that failed the answer is kept, and the next start does the rest.
export async function keepTrial(speaker?: string): Promise<boolean> {
  const said = await send('/api/trial', 'POST', { works: true }, speaker);
  const status = typeof said === 'object' && said !== null && 'status' in said ? said.status : '';
  return status !== 'kept';
}

// They do not: once a key was held on the speaker (ADR 0055) it restarts into the software it
// had before.
export async function endTrial(speaker?: string): Promise<unknown> {
  return send('/api/trial/back', 'POST', { confirm: true }, speaker);
}

// A short tone, to answer the question by.
export async function playTrialSound(speaker?: string): Promise<unknown> {
  return send('/api/trial/sound', 'POST', undefined, speaker);
}
