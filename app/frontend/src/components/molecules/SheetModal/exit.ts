// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { MS } from '../../../ui/curves';
import { lessMotion } from '../../../ui/lessMotion';

// How long a layer takes to leave, for what waits for it (the drawer's next page): none
// for less motion.
export function exitDuration(): number {
  return lessMotion() ? 0 : MS.exit;
}
