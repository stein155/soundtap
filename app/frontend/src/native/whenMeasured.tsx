// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, lazy, type ComponentType, type ReactElement } from 'react';
import {
  SafeAreaInsetsContext,
  SafeAreaProvider,
  initialWindowMetrics,
} from 'react-native-safe-area-context';
import { setStartInsets } from '../ui/startInsets';

// A screen whose code is read only once the phone's screen is there and measured. A tap on a
// home screen widget starts the app's code without a screen, and the tokens read then
// (ui/tokens.native.ts) had no status bar: the app opened after it stood under the notch.
export function whenMeasured<P extends object>(
  load: () => Promise<{ default: ComponentType<P> }>
): (props: P) => ReactElement {
  const Screen = lazy(load);
  return function Measured(props: P): ReactElement {
    return (
      // It draws what is in it only once it knows the insets.
      <SafeAreaProvider initialMetrics={initialWindowMetrics}>
        <SafeAreaInsetsContext.Consumer>
          {(insets) => {
            if (insets === null) return null;
            setStartInsets(insets);
            return (
              <Suspense fallback={null}>
                <Screen {...props} />
              </Suspense>
            );
          }}
        </SafeAreaInsetsContext.Consumer>
      </SafeAreaProvider>
    );
  };
}
