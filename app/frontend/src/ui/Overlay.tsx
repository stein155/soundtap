// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, type ReactElement, type ReactNode } from 'react';
import { useDialogFocus } from '../hooks/useDialogFocus';
import { useEscape } from '../hooks/useEscape';

// A page over the whole app that holds the focus until it goes (an alert dialog): Escape,
// or the phone's back, closes it. The web's is a focusable element of its own;
// Overlay.native.tsx is a modal.
export function Overlay({
  label,
  onClose,
  children,
}: {
  readonly label: string;
  readonly onClose: () => void;
  readonly children: ReactNode;
}): ReactElement {
  const ref = useRef<HTMLDivElement>(null);
  useDialogFocus(ref, true);
  useEscape(true, onClose);
  return (
    <div
      ref={ref}
      tabIndex={-1}
      role="alertdialog"
      aria-modal="true"
      aria-label={label}
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 90,
        display: 'flex',
        flexDirection: 'column',
        overflowY: 'auto',
        background: 'var(--bg)',
        outline: 'none',
      }}
    >
      {children}
    </div>
  );
}
