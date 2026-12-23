// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getWidgetInfo, requestWidgetUpdateById } from 'react-native-android-widget';
import { initialLang } from '../../hooks/useLanguage';
import { pauseKey, playPreset, setPaused, stopPlayback } from '../../lib/api';
import { currentLang, makeT, setCurrentLang, type TranslateFn } from '../../lib/i18n';
import { setGateway } from '../../lib/origin';
import { hydratePrefs, readPref } from '../../lib/storage';
import { appT } from '../appMessages';
import { GATEWAY_PREF, pinned } from '../gatewayPref';
import { keptCovers, loadCovers } from './covers';
import { drawNoSpeaker, drawWidget } from './look';
import { chosenSpeaker, keepView, keptView } from './store';
import { afterButton, askSpeaker, emptyView, startingPreset, type WidgetView } from './view';

// The names app.config.js gives the widgets: the large one with the presets, and the small one
// with only the bar of what plays.
export const PRESETS_WIDGET = 'Presets';
export const PLAYER_WIDGET = 'Player';
const WIDGETS = [PRESETS_WIDGET, PLAYER_WIDGET];

// A station the speaker took can still be buffering when it answers: it is asked again until
// it plays, for a few seconds. Android ends a widget's work after 30.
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

// The widgets on the home screen, each with its speaker.
async function placed(): Promise<{ widgetName: string; widgetId: number; speaker: string }[]> {
  const infos = await Promise.all(WIDGETS.map(async (name) => getWidgetInfo(name)));
  return Promise.all(
    infos.flat().map(async ({ widgetName, widgetId }) => ({
      widgetName,
      widgetId,
      speaker: await chosenSpeaker(widgetId),
    }))
  );
}

// Draws every widget of a speaker, so two of the same one never disagree.
async function drawAll(speaker: string, view: WidgetView | null, t: TranslateFn): Promise<void> {
  const widgets = (await placed()).filter((w) => w.speaker === speaker);
  if (widgets.length === 0) return;
  const covers = view === null ? new Map<string, string>() : await keptCovers(speaker, view);
  await Promise.all(
    widgets.map(async ({ widgetName, widgetId }) =>
      requestWidgetUpdateById({
        widgetName,
        widgetId,
        renderWidget: ({ height }) =>
          view === null
            ? drawNoSpeaker(appT(currentLang())('widgetNoSpeaker'))
            : drawWidget(view, { t, covers, small: widgetName === PLAYER_WIDGET, height }),
      })
    )
  );
}

// The newest thing asked of each speaker: an answer to an older one is no longer drawn.
const turns = new Map<string, number>();
function takeTurn(speaker: string): () => boolean {
  const turn = (turns.get(speaker) ?? 0) + 1;
  turns.set(speaker, turn);
  return () => turns.get(speaker) === turn;
}

const wait = async (ms: number) =>
  new Promise<void>((done) => {
    setTimeout(done, ms);
  });

async function settle(
  speaker: string,
  { t, mine, times }: { t: TranslateFn; mine: () => boolean; times: number }
): Promise<void> {
  const before = (await keptView(speaker)) ?? emptyView(t);
  const view = await askSpeaker(speaker, before, t);
  if (!mine()) return;
  await keepView(speaker, view);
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
  await drawAll(speaker, found ? ((await keptView(speaker)) ?? emptyView(t)) : null, t);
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
  const widgets = await placed();
  await Promise.all([...new Set(widgets.map((w) => w.speaker))].map(refresh));
}

// Something a tap asks of the speaker: the widgets show it at once (`now`), then what came
// of it. A speaker that fails says so through the refresh.
async function act(
  speaker: string,
  now: (before: WidgetView, t: TranslateFn) => WidgetView,
  ask: (before: WidgetView) => Promise<unknown>
): Promise<void> {
  const { t, found } = await ready();
  if (!found) {
    await drawAll(speaker, null, t);
    return;
  }
  const mine = takeTurn(speaker);
  const before = (await keptView(speaker)) ?? emptyView(t);
  await drawAll(speaker, now(before, t), t);
  await ask(before).catch(() => undefined);
  if (mine()) await settle(speaker, { t, mine, times: AGAIN_TIMES });
}

export async function tapPreset(speaker: string, index: number): Promise<void> {
  await act(
    speaker,
    (before, t) => startingPreset(before, index, t),
    async () => playPreset(index + 1, false, null, speaker)
  );
}

// The bar's button: stops radio, and pauses or resumes what can.
export async function tapButton(speaker: string): Promise<void> {
  await act(speaker, afterButton, async ({ button, phone }) => {
    if (button === null) return undefined;
    if (button === 'stop') return stopPlayback(speaker);
    return (phone ? pauseKey : setPaused)(button === 'pause', speaker);
  });
}

export async function tapRefresh(speaker: string): Promise<void> {
  await act(
    speaker,
    (before, t) => ({ ...before, line: t('connecting'), offline: false }),
    async () => Promise.resolve()
  );
}
