// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useLayoutEffect } from 'react';
import { BackHandler } from 'react-native';

// The app's useEscape (useEscape.ts): Android's back button and back gesture close the top
// overlay, as Escape and the browser's back do on the web. With nothing open, back leaves the
// app as usual. iOS has no back button; a swipe from the left edge does the same there
// (ui/edgeSwipe.native.ts), and its sheets close by a swipe down and their own buttons too.
interface Entry {
  run: () => void;
}
const stack: Entry[] = [];

function register(run: () => void): () => void {
  const entry: Entry = { run };
  stack.push(entry);
  const sub = BackHandler.addEventListener('hardwareBackPress', () => {
    if (stack.at(-1) !== entry) return false;
    entry.run();
    return true;
  });
  return () => {
    sub.remove();
    stack.splice(stack.indexOf(entry), 1);
  };
}

// Back pressed inside a Modal: Android hands it to the Modal's onRequestClose, not to
// BackHandler, so the sheet asks the stack itself. The last one registered goes back a step
// (a page inside the sheet), or closes the sheet when the sheet is the last one.
export function escapeTop(): boolean {
  const top = stack.at(-1);
  if (!top) return false;
  top.run();
  return true;
}

export function useEscape(active: boolean, onEscape: () => void, layer = false): void {
  const handle = useEffectEvent(onEscape);
  useLayoutEffect(() => (active && layer ? register(() => handle()) : undefined), [active, layer]);
  useEffect(() => (active && !layer ? register(() => handle()) : undefined), [active, layer]);
}
