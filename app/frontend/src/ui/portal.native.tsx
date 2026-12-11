// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  Fragment,
  useEffect,
  useId,
  useLayoutEffect,
  useState,
  type ReactElement,
  type ReactNode,
} from 'react';
import { View } from 'react-native';

// The app's portal (portal.tsx): the host draws what each Portal hands it, in the order
// they came, as the web's portals append to their element: a page opened from a page draws
// after it instead of over it. The Portal's owner keeps rendering it, so what it draws
// keeps its state across the move.
export interface PortalLayer {
  readonly set: (key: string, node: ReactNode) => void;
}

const hide = { display: 'none' } as const;
// What is shown stretches down the page's column, as the web's stylesheet stretches a box
// that holds a Save bar ([data-sheet-body] :has([data-save-bar]), theme/marks.ts): the bar
// at the end of a short page then sits at the bottom of the screen. The app has no
// selectors, so every such box stretches; one without a bar shows nothing of it.
const fill = { flexGrow: 1 } as const;

export function Portal({
  into,
  children,
}: {
  readonly into: PortalLayer;
  readonly children: ReactNode;
}): null {
  const key = useId();
  useLayoutEffect(() => into.set(key, children));
  useEffect(() => () => into.set(key, null), [into, key]);
  return null;
}

export function PortalHost({
  onLayer,
  hidden,
}: {
  readonly onLayer: (layer: PortalLayer | null) => void;
  readonly hidden: boolean;
}): ReactElement {
  const [nodes, setNodes] = useState<ReadonlyMap<string, ReactNode>>(new Map());
  useEffect(() => {
    onLayer({
      set: (key, node) =>
        setNodes((was) => {
          if (node === null && !was.has(key)) return was;
          const next = new Map(was);
          if (node === null) next.delete(key);
          else next.set(key, node);
          return next;
        }),
    });
    return () => onLayer(null);
  }, [onLayer]);
  return (
    <View style={hidden ? hide : fill}>
      {[...nodes].map(([key, node]) => (
        <Fragment key={key}>{node}</Fragment>
      ))}
    </View>
  );
}

export function Hideable({
  hidden,
  children,
}: {
  readonly hidden: boolean;
  readonly children: ReactNode;
}): ReactElement {
  return <View style={hidden ? hide : fill}>{children}</View>;
}
