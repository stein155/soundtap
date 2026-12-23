// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { addVoltraListener } from '@use-voltra/ios-client';
import { AppState } from 'react-native';
import { tapOf } from './ios/shown';
import { drawModels } from './screen.ios';
import { ready, refreshAll, tapButton, tapPreset, tapRefresh } from './update';

async function onTap(id: string): Promise<void> {
  const tap = tapOf(id);
  if (tap?.on === 'preset') return tapPreset(tap.speaker, tap.index);
  if (tap?.on === 'button') return tapButton(tap.speaker);
  if (tap?.on === 'refresh') return tapRefresh(tap.speaker);
  return undefined;
}

const quietly = (work: Promise<unknown>) => {
  void work.catch(() => undefined);
};

// The home screen widgets on an iPhone (widget-config.js names them; index.ts is Android's).
// A tap starts the app without a screen when it was closed, and comes in here. They are brought
// up to date when the app is left, as they then come into sight.
export function registerWidgets(): void {
  addVoltraListener('interaction', (event) => quietly(onTap(event.identifier)));
  // Opened, and not started by a tap on a widget. On the very first start there is no speaker to
  // ask yet: the next time the app comes into sight there is.
  if (AppState.currentState !== 'background') quietly(ready().then(drawModels));
  AppState.addEventListener('change', (state) => {
    if (state === 'active') quietly(drawModels());
    if (state === 'background') quietly(refreshAll());
  });
}
