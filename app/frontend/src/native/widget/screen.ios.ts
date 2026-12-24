// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import AsyncStorage from '@react-native-async-storage/async-storage';
import {
  preloadImages,
  reloadWidgets,
  setWidgetParameterOptions,
  updateDynamicWidget,
} from '@use-voltra/ios-client';
import { getDevices } from '../../lib/api';
import { initials, stationColor } from '../../lib/artwork';
import { currentLang, type TranslateFn } from '../../lib/i18n';
import { byName } from '../../lib/rooms';
import type { SpeakerDevice } from '../../lib/types';
import { appT } from '../appMessages';
import { keptCovers, type Covers } from './covers';
import { WIDGETS, artKey, type Drawn, type Shown } from './ios/shown';
import { modelText } from './modelText';
import { usualSpeaker, type WidgetView } from './view';

// The widgets on the iPhone's home screen; screen.ts is Android's. iOS does not tell which
// speaker a widget is for, and runs none of the app's code when one is placed: every speaker is
// kept drawn, and the widget takes the one chosen in "Edit Widget".

// What the widgets were last handed, kept because each update replaces all of it. The number
// goes up when Shown changes shape.
const KEY = 'soundtap.widget-shown.1';
const ART_KEY = 'soundtap.widget-art.1';
let shown: Promise<Shown> | null = null;

async function lastShown(): Promise<Shown> {
  shown ??= AsyncStorage.getItem(KEY).then(
    // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- change() wrote it, under this shape's own key
    (kept) => (kept === null ? {} : (JSON.parse(kept) as Shown)),
    () => ({})
  );
  return shown;
}

// Each change is made to the one before it: the speakers are asked at the same time, and one
// that answers may not undo another.
async function change(to: (before: Shown) => Shown): Promise<void> {
  shown = lastShown().then(to);
  const next = await shown;
  await Promise.all(WIDGETS.map(async (widget) => updateDynamicWidget(widget, next)));
  await AsyncStorage.setItem(KEY, JSON.stringify(next)).catch(() => undefined);
}

const symbol = {
  stop: 'stop.fill',
  pause: 'pause.fill',
  resume: 'play.fill',
  bluetooth: 'wave.3.right',
  tv: 'tv',
  aux: 'cable.connector',
};

function drawnOf(view: WidgetView, covers: Covers): Drawn {
  const cover = (url: string | null) => (url === null ? null : (covers.get(url) ?? null));
  return {
    name: view.speakerName,
    model: view.model,
    presets: view.presets.map(
      (preset) =>
        preset && {
          name: preset.name,
          cover: cover(preset.logo),
          mark: initials(preset.name),
          colour: stationColor(preset.name),
        }
    ),
    active: view.state === 'idle' ? -1 : view.active,
    playing: view.playing
      ? { name: view.title, cover: cover(view.art), mark: view.mark, colour: view.markColor }
      : null,
    starting: view.state === 'starting',
    line: view.line,
    input: view.input && symbol[view.input],
    button: view.button && symbol[view.button],
    at: Date.now(),
  };
}

// The drawings of the speakers, as pictures the widgets can show. iOS makes them in a web view,
// which works only while the app is open; until then a widget has a symbol there. One at a time,
// so what is done stays done when the app is left halfway.
export async function drawModels(): Promise<void> {
  const devices = await getDevices();
  const kept = new Set((await AsyncStorage.getItem(ART_KEY).catch(() => null))?.split('|'));
  const wanted = [...new Set(devices.map((d) => d.model))]
    .flatMap((model) => [false, true].map((lifted) => ({ model, lifted })))
    .filter(({ model, lifted }) => !kept.has(artKey(model, lifted)));
  for (const { model, lifted } of wanted) {
    const key = artKey(model, lifted);
    const picture = { key, svg: modelText(model, lifted), width: 28, height: 28 };
    // eslint-disable-next-line no-await-in-loop -- one at a time, so that a drawing made stays made when the app is left halfway
    const { succeeded } = await preloadImages([picture]);
    if (succeeded.length > 0) kept.add(key);
    // eslint-disable-next-line no-await-in-loop -- kept after each drawing, so that it is not made again after the app was left halfway
    await AsyncStorage.setItem(ART_KEY, [...kept].join('|'));
  }
  if (wanted.some((w) => kept.has(artKey(w.model, w.lifted)))) await reloadWidgets([...WIDGETS]);
}

// The speakers "Edit Widget" lists, the first being the one a new widget is for.
async function offer(devices: SpeakerDevice[]): Promise<void> {
  const usual = usualSpeaker(devices);
  const options = [...devices]
    .sort(byName)
    .sort((a, b) => Number(b.id === usual) - Number(a.id === usual))
    .map(({ id, name }) => ({ value: id, title: name }));
  await Promise.all(
    WIDGETS.map(async (widget) =>
      setWidgetParameterOptions(widget, 'speaker', options).catch(() => undefined)
    )
  );
}

// The speakers to keep drawn: all of them, or the ones last seen while none answers.
export async function speakersShown(): Promise<string[]> {
  const devices = await getDevices().catch(() => []);
  if (devices.length === 0) {
    const known = Object.keys((await lastShown()).speakers ?? {});
    return known.length === 0 ? [''] : known;
  }
  const ids = devices.map((d) => d.id);
  await change(({ speakers = {}, ...before }) => ({
    ...before,
    usual: usualSpeaker(devices),
    speakers: Object.fromEntries(Object.entries(speakers).filter(([id]) => ids.includes(id))),
  }));
  await offer(devices);
  return ids;
}

// Hands the widgets a speaker's new state; null is for an app that has not found one yet.
export async function drawAll(
  speaker: string,
  view: WidgetView | null,
  t: TranslateFn
): Promise<void> {
  const texts = {
    none: appT(currentLang())('widgetNoSpeaker'),
    empty: t('presetOpen'),
    connecting: t('connecting'),
  };
  if (view === null) {
    await change(() => texts);
    return;
  }
  const covers = await keptCovers(speaker, view);
  const drawn = drawnOf({ ...view, line: view.offline ? t('offline') : view.line }, covers);
  await change((before) => ({
    ...before,
    ...texts,
    speakers: { ...before.speakers, [speaker]: drawn },
  }));
}
