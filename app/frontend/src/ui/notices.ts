// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useId, useSyncExternalStore, type ReactNode } from 'react';

// Where the app's notices show on Android. A sheet there is a window of its own over the
// whole app, the notices with it, so while one is open the notices are drawn in it: in the
// top one, as the last opened lies over the rest. The web and iOS keep them over everything
// themselves (TopLayer, Above.native.tsx).
let notices: ReactNode = null;
let windows: readonly string[] = [];
const listeners = new Set<() => void>();
const changed = (): void => {
  for (const listener of listeners) listener();
};
const subscribe = (listener: () => void): (() => void) => {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
};

// Hands the notices to the open windows; whether there is one, which then draws them.
export function useNoticesOut(shown: ReactNode): boolean {
  useEffect(() => {
    notices = shown;
    changed();
  }, [shown]);
  useEffect(
    () => () => {
      notices = null;
      changed();
    },
    []
  );
  const inWindow = () => windows.length > 0;
  return useSyncExternalStore(subscribe, inWindow, inWindow);
}

// The notices for a window to draw over what it holds, while it is the top one.
export function useNoticesIn(open: boolean): ReactNode {
  const id = useId();
  useEffect(() => {
    if (!open) return undefined;
    windows = [...windows, id];
    changed();
    return () => {
      windows = windows.filter((each) => each !== id);
      changed();
    };
  }, [open, id]);
  const mine = (): ReactNode => (windows.at(-1) === id ? notices : null);
  return useSyncExternalStore(subscribe, mine, mine);
}
