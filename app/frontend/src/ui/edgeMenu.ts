// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The menu a swipe from the left edge opens where there is nothing to go back to.
export interface EdgeMenu {
  readonly open: boolean;
  readonly show: () => void;
}
