// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, useContext, useEffect, useState, useSyncExternalStore } from 'react';

// Which layer is on top: on a TV the page under a layer keeps its own focus while the
// layer has the remote's, so a button there would still show it was chosen. Only the top
// layer's buttons show their focus (ui/Tap.tsx). Layers open side by side (the player's
// sheets) as well as inside each other, so the last one opened is the top one.
const stack: number[] = [];
let next = 1;
const listeners = new Set<() => void>();
const changed = (): void => {
  for (const l of listeners) l();
};
const subscribe = (l: () => void): (() => void) => {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
};
const top = (): number => stack.at(-1) ?? 0;

// The layer what is drawn here lies in: 0 for the page.
export const LayerId = createContext(0);

// Puts a layer on top while it is drawn; its id goes to what it draws (LayerId).
export function useLayerOpen(shown: boolean): number {
  const [id] = useState(() => {
    next += 1;
    return next;
  });
  useEffect(() => {
    if (!shown) return undefined;
    stack.push(id);
    changed();
    return () => {
      stack.splice(stack.indexOf(id), 1);
      changed();
    };
  }, [shown, id]);
  return id;
}

// Whether another layer lies over this one (useLayerOpen's id) right now, for a handler. A
// layer still on its way in is not on the stack yet, and nothing lies over it.
export const isCovered = (id: number): boolean => stack.includes(id) && top() !== id;

// Whether what is drawn here lies in the top layer.
export function useInTopLayer(): boolean {
  const id = useContext(LayerId);
  const onTop = (): boolean => top() === id;
  return useSyncExternalStore(subscribe, onTop, onTop);
}
