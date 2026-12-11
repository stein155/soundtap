// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode } from 'react';
import type { SubPageAction } from '../../../hooks/useSubPage';

// One set of props for the web's Sheet (index.tsx) and the app's (index.native.tsx), so the
// pair cannot drift apart in what a page can ask of it.
export interface SheetProps {
  // The X on the right: leaves the whole page.
  readonly onExit?: (() => void) | undefined;
  // The back chevron on the left, only when there is a level to go up to.
  readonly onBack?: (() => void) | undefined;
  readonly backLabel?: string;
  // The page's title, in the middle of the bar.
  readonly headline?: ReactNode;
  // The page's name for a screen reader where the headline is not plain text (the web's).
  readonly label?: string;
  // A bar of the page's own in place of this header (the source pages' top bar).
  readonly bar?: ReactNode;
  // Takes the place of the title, as Stockholm's search does: the X then steps back.
  readonly field?: ReactNode | undefined;
  // Rows between the header and the scrolling body (tabs).
  readonly toolbar?: ReactNode;
  // A button of the page's own beside the X (Wi-Fi's search again).
  readonly action?: SubPageAction | undefined;
  // Where in a nested list the body is (a browse level).
  readonly scrollKey?: string;
  readonly children: ReactNode;
}
