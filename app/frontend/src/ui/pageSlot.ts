// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  createContext,
  useCallback,
  useContext,
  useId,
  useLayoutEffect,
  useSyncExternalStore,
} from 'react';

// What a box straight on a row's own page is, for how far it stands off the one above it:
// the web's rule for [data-page-body] (theme/marks.ts) finds that by the elements it is
// made of; the app has no selectors, so the box says it (molecules/Accordion). A group
// under a grey bar, a card of its own, a hint or a note.
export type BoxKind = 'group' | 'card' | 'hint' | 'note';

interface Box {
  kind: BoxKind;
  // Where it is on the page once laid out, for the order of the boxes: one that comes
  // later (a list that loads) may stand above one that was there first.
  y: number | null;
  since: number;
}

// The boxes of one page. Each box draws again when the order around it changes.
export class PageBoxes {
  private readonly boxes = new Map<string, Box>();
  private readonly listeners = new Set<() => void>();
  private version = 0;
  private count = 0;

  public readonly subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  public readonly snapshot = (): number => this.version;

  public set(id: string, kind: BoxKind): void {
    const box = this.boxes.get(id);
    if (box?.kind === kind) return;
    if (box) box.kind = kind;
    else this.boxes.set(id, { kind, y: null, since: (this.count += 1) });
    this.changed();
  }

  public drop(id: string): void {
    if (this.boxes.delete(id)) this.changed();
  }

  public place(id: string, y: number): void {
    const box = this.boxes.get(id);
    if (!box || box.y === y) return;
    const was = this.order().join();
    box.y = y;
    if (this.order().join() !== was) this.changed();
  }

  // How far the box stands off the box before it, on top of the page's gap of 12 px, as
  // the web's [data-page-body] rules.
  public margin(id: string): number {
    const order = this.order();
    const at = order.indexOf(id);
    const kind = this.boxes.get(id)?.kind;
    const before = at > 0 ? this.boxes.get(order[at - 1] ?? '')?.kind : undefined;
    if (!kind || !before) return 0;
    if (kind === 'group') {
      // A note that opens the page joins the page's title: the bar follows its padding.
      if (before === 'note' && at === 1) return 0;
      // The bar is the separation from a group above; after anything else it keeps 16.
      return before === 'group' ? -12 : 4;
    }
    // A card of its own after another group or card stands 16 off it.
    return kind === 'card' && (before === 'group' || before === 'card') ? 4 : 0;
  }

  private changed(): void {
    this.version += 1;
    for (const listener of this.listeners) listener();
  }

  private order(): string[] {
    return [...this.boxes.entries()]
      .sort(([, a], [, b]) => {
        const by = (a.y ?? Infinity) - (b.y ?? Infinity);
        return by === 0 || Number.isNaN(by) ? a.since - b.since : by;
      })
      .map(([id]) => id);
  }
}

// The page's boxes; null inside a box, whose contents are not on the page itself.
export const PageBoxesContext = createContext<PageBoxes | null>(null);

const nothing = () => () => undefined;
const zero = () => 0;

// A box on a row's own page says what it is. `own` is whether it is straight on the page
// (a hint there drops its own margin), `margin` how far it stands off the box before it;
// `onY` goes on its outermost view, through ui/placed.
export function usePageBox(kind: BoxKind): {
  own: boolean;
  margin: number;
  onY: ((y: number) => void) | undefined;
} {
  const boxes = useContext(PageBoxesContext);
  const id = useId();
  useSyncExternalStore(boxes?.subscribe ?? nothing, boxes?.snapshot ?? zero);
  useLayoutEffect(() => {
    boxes?.set(id, kind);
  }, [boxes, id, kind]);
  useLayoutEffect(() => () => boxes?.drop(id), [boxes, id]);
  const onY = useCallback((y: number) => boxes?.place(id, y), [boxes, id]);
  if (!boxes) return { own: false, margin: 0, onY: undefined };
  return { own: true, margin: boxes.margin(id), onY };
}
