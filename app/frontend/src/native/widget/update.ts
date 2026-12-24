// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { initialLang } from '../../hooks/useLanguage';
import { pauseKey, playPreset, setPaused, stopPlayback } from '../../lib/api';
import { makeT, setCurrentLang, type TranslateFn } from '../../lib/i18n';
import { setGateway } from '../../lib/origin';
import { hydratePrefs, readPref } from '../../lib/storage';
import { GATEWAY_PREF, pinned } from '../gatewayPref';
import { loadCovers } from './covers';
import { drawAll, speakersShown } from './screen';
import { keepView, keptView } from './store';
import {
  addressOf,
  afterButton,
  askSpeaker,
  emptyView,
  lastUsed,
  startingPreset,
  type WidgetView,
} from './view';

// A station the speaker took can still be buffering when it answers: it is asked again until
// it plays, for a few seconds. Android ends a widget's work after 30, and iOS
// may stop it sooner.
const AGAIN_MS = 1500;
const AGAIN_TIMES = 4;

// The app's code may run for a widget alone, without the app: what the app's start sets up
// (shell/boot, shell/Gateway) is then still to do.
let prefs: Promise<void> | null = null;
export async function ready(): Promise<{ t: TranslateFn; found: boolean }> {
  prefs ??= hydratePrefs().catch(() => undefined);
  await prefs;
  const gateway = pinned ?? readPref(GATEWAY_PREF);
  if (gateway) setGateway(gateway);
  const lang = initialLang();
  setCurrentLang(lang);
  return { t: makeT(lang), found: Boolean(gateway) };
}

// The newest thing asked of each speaker: an answer to an older one is no longer drawn.
const turns = new Map<string, number>();
function takeTurn(speaker: string): () => boolean {
  const turn = (turns.get(speaker) ?? 0) + 1;
  turns.set(speaker, turn);
  return () => turns.get(speaker) === turn;
}

// How a widget's speaker was last seen. Kept by the speaker's own id: a widget nobody chose
// one for changes speaker with the app, and may not show one's presets and play another's.
const lastSeen = async (speaker: string) => keptView(speaker || lastUsed());

const wait = async (ms: number) =>
  new Promise<void>((done) => {
    setTimeout(done, ms);
  });

async function settle(
  speaker: string,
  { t, mine, times }: { t: TranslateFn; mine: () => boolean; times: number }
): Promise<void> {
  const before = (await lastSeen(speaker)) ?? emptyView(t);
  const view = await askSpeaker(speaker, before, t);
  if (!mine()) return;
  await keepView(speaker || lastUsed(), view);
  await drawAll(speaker, view, t);
  const came = await loadCovers(speaker, view).catch(() => false);
  if (came && mine()) await drawAll(speaker, view, t);
  if (view.state !== 'starting' || times <= 0) return;
  await wait(AGAIN_MS);
  if (mine()) await settle(speaker, { t, mine, times: times - 1 });
}

// Draws a speaker's widgets as they were last seen, without asking the speaker.
export async function redraw(speaker: string): Promise<void> {
  const { t, found } = await ready();
  await drawAll(speaker, found ? ((await lastSeen(speaker)) ?? emptyView(t)) : null, t);
}

// Asks the speaker, and draws its widgets.
export async function refresh(speaker: string): Promise<void> {
  const { t, found } = await ready();
  if (!found) {
    await drawAll(speaker, null, t);
    return;
  }
  await settle(speaker, { t, mine: takeTurn(speaker), times: AGAIN_TIMES });
}

export async function refreshAll(): Promise<void> {
  await ready();
  await Promise.all((await speakersShown()).map(refresh));
}

// Something a tap asks of the speaker: the widgets show it at once (`now`), then what came
// of it. A speaker that fails says so through the refresh.
async function act(
  speaker: string,
  now: (before: WidgetView, t: TranslateFn) => WidgetView,
  ask: (before: WidgetView, address: string) => Promise<unknown>
): Promise<void> {
  const { t, found } = await ready();
  if (!found) {
    await drawAll(speaker, null, t);
    return;
  }
  const mine = takeTurn(speaker);
  const before = (await lastSeen(speaker)) ?? emptyView(t);
  await drawAll(speaker, now(before, t), t);
  // The speaker the widget shows takes the tap. For a widget nobody chose one for, the usual
  // speaker can be another one by now: the one last used in the app was away when the widget
  // was drawn, and another stood in. A widget with a speaker chosen for it is of that one.
  await Promise.resolve(speaker || before.id || addressOf(speaker))
    .then(async (address) => ask(before, address))
    .catch(() => undefined);
  if (mine()) await settle(speaker, { t, mine, times: AGAIN_TIMES });
}

export async function tapPreset(speaker: string, index: number): Promise<void> {
  await act(
    speaker,
    (before, t) => startingPreset(before, index, t),
    async (_, address) => playPreset(index + 1, false, null, address)
  );
}

// The bar's button: stops radio, and pauses or resumes what can.
export async function tapButton(speaker: string): Promise<void> {
  await act(speaker, afterButton, async ({ button, phone }, address) => {
    if (button === null) return undefined;
    if (button === 'stop') return stopPlayback(address);
    return (phone ? pauseKey : setPaused)(button === 'pause', address);
  });
}

export async function tapRefresh(speaker: string): Promise<void> {
  await act(
    speaker,
    (before, t) => ({ ...before, line: t('connecting'), offline: false }),
    async () => Promise.resolve()
  );
}
