// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getWidgetInfo, requestWidgetUpdateById } from 'react-native-android-widget';
import { currentLang, type TranslateFn } from '../../lib/i18n';
import { appT } from '../appMessages';
import { keptCovers } from './covers';
import { drawNoSpeaker, drawWidget } from './look';
import { chosenSpeaker } from './store';
import type { WidgetView } from './view';

// The widgets on Android's home screen; screen.ios.ts is the iPhone's.

// The names app.config.js gives the widgets: the large one with the presets, and the small one
// with only the bar of what plays.
const PRESETS_WIDGET = 'Presets';
const PLAYER_WIDGET = 'Player';
const WIDGETS = [PRESETS_WIDGET, PLAYER_WIDGET];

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

// The speakers that have a widget.
export async function speakersShown(): Promise<string[]> {
  return [...new Set((await placed()).map((w) => w.speaker))];
}

// Draws every widget of a speaker, so two of the same one never disagree; null is for an app
// that has not found a speaker yet.
export async function drawAll(
  speaker: string,
  view: WidgetView | null,
  t: TranslateFn
): Promise<void> {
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
