// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import AsyncStorage from '@react-native-async-storage/async-storage';
import type { WidgetView } from './view';

// What the widgets keep on the phone: the speaker each one is for, and what each speaker was
// last seen doing. A tap often starts the app's code from nothing, with only this to draw from.
const choiceKey = (widgetId: number) => `soundtap.widget.${widgetId}`;
// The number goes up when WidgetView changes shape: an older one is then not read.
const viewKey = (speaker: string) => `soundtap.widget-view.1.${speaker}`;

// The speaker a widget is for, by its id; '' is the one the app reaches the others through,
// for a widget nobody chose one for.
export async function chosenSpeaker(widgetId: number): Promise<string> {
  return (await AsyncStorage.getItem(choiceKey(widgetId)).catch(() => null)) ?? '';
}

export async function chooseSpeaker(widgetId: number, speaker: string): Promise<void> {
  await AsyncStorage.setItem(choiceKey(widgetId), speaker);
}

export async function forgetWidget(widgetId: number): Promise<void> {
  await AsyncStorage.removeItem(choiceKey(widgetId)).catch(() => null);
}

export async function keptView(speaker: string): Promise<WidgetView | null> {
  try {
    const kept = await AsyncStorage.getItem(viewKey(speaker));
    // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- keepView wrote it, under this shape's own key
    return kept === null ? null : (JSON.parse(kept) as WidgetView);
  } catch {
    return null;
  }
}

export async function keepView(speaker: string, view: WidgetView): Promise<void> {
  await AsyncStorage.setItem(viewKey(speaker), JSON.stringify(view)).catch(() => null);
}
