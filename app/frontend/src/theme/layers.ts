// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The layers on the web (molecules/SheetModal host.tsx) and the notices above them
// (molecules/TopLayer): where they stand over the page, and the keyboard's ring inside
// them, in ink. Their frames and their motion are the components' own.
export const layers = `
  .overlay,
  .top-layer {
    --focus: var(--ink);
    --press: color-mix(in srgb, var(--ink) 7%, transparent);
  }

  .overlay :focus-visible {
    outline: 2px solid var(--focus);
    outline-offset: 2px;
  }

  .overlay svg {
    display: block;
  }

  .overlay {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: flex;
    flex-direction: column;
  }

  /* notices above everything (components/molecules/TopLayer) */
  .top-layer {
    position: fixed;
    inset: 0;
    z-index: 80;
    display: flex;
    justify-content: center;
    pointer-events: none;
  }

  .top-layer-frame {
    position: relative;
    width: 100%;
    max-width: var(--shell-max);
    height: 100%;
  }
`;
