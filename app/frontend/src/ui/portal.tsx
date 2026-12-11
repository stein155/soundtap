// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { createPortal } from 'react-dom';

// A place elsewhere in the tree that a component draws into while it stays the owner of what
// it draws (a settings row's page, drawn in the sheet's layer). On the web an element and
// React's portal; in the app a host of its own (portal.native.tsx).
export type PortalLayer = HTMLElement;

export function Portal({
  into,
  children,
}: {
  readonly into: PortalLayer;
  readonly children: ReactNode;
}): ReactElement {
  return createPortal(children, into);
}

// The layer itself, hidden while nothing shows in it.
export function PortalHost({
  onLayer,
  hidden,
}: {
  readonly onLayer: (layer: PortalLayer | null) => void;
  readonly hidden: boolean;
}): ReactElement {
  return <div ref={onLayer} hidden={hidden} />;
}

// Content kept mounted but out of sight (the settings list under an open page).
export function Hideable({
  hidden,
  children,
}: {
  readonly hidden: boolean;
  readonly children: ReactNode;
}): ReactElement {
  return <div hidden={hidden}>{children}</div>;
}
