// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { AppState, Platform } from 'react-native';
import {
  registerWidgetConfigurationScreen,
  registerWidgetTaskHandler,
} from 'react-native-android-widget';
import { whenMeasured } from '../whenMeasured';
import { onWidget } from './handler';
import { refreshAll } from './update';

// The home screen widgets, on Android alone (app.config.js names them): what a tap or a
// placed widget runs, the page to choose its speaker on, and an update when the app is left,
// as its widgets then come back into sight.
export function registerWidgets(): void {
  if (Platform.OS !== 'android') return;
  registerWidgetTaskHandler(onWidget);
  registerWidgetConfigurationScreen(whenMeasured(async () => import('./Chooser')));
  AppState.addEventListener('change', (state) => {
    if (state === 'background') void refreshAll().catch(() => undefined);
  });
}
