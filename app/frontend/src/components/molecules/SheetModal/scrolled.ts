// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Whether something between where a finger is and the layer has scrolled from its top.
export function scrolled(target: EventTarget | null, layer: HTMLElement): boolean {
  for (let n = target instanceof Element ? target : null; n && n !== layer; n = n.parentElement)
    if (n.scrollTop > 0) return true;
  return false;
}
