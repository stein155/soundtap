// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What the web still draws by rule for components that are React Native now, found by
// their data marks (ui/mark.ts): how the boxes of a page stand off each other where that
// depends on what follows what, and what an input shows that React Native has no style
// for. The app lays these out itself.
export const marks = `
  /* A page with a Save bar is a column down to the bottom of the screen, through every box
     that holds the bar: on a short page the bar sits at the bottom (its margin-top: auto),
     on a long one it sticks there while the page scrolls under it. */
  [data-sheet-body]:has([data-save-bar]),
  [data-sheet-body] :has([data-save-bar]):not([hidden]) {
    display: flex;
    flex-direction: column;
  }

  [data-sheet-body] :has([data-save-bar]):not([hidden]) {
    flex: 1 0 auto;
  }

  /* What comes before the bar keeps its distance from it once the page is long. */
  [data-sheet-body] :has(+ [data-save-bar]) {
    margin-bottom: 18px;
  }

  /* A note that opens the page says what it is for: on white right under the bar, which
     holds the page's title (docs/decisions/0142, rule 10). */
  [data-page-body] > [data-note]:first-child {
    margin: 0 calc(-1 * var(--page-gutter, 0px)) 4px;
    padding: 14px var(--page-gutter, 16px) 22px;
    background: var(--surface);
    font-size: 14px;
    color: var(--ink-3);
  }

  /* The search sheet's field: its own clear button, a lighter placeholder. */
  [data-search-input]::-webkit-search-cancel-button {
    display: none;
  }

  [data-search-input][data-search-input]:focus-visible {
    outline: none;
  }

  [data-search-input]::placeholder {
    font-weight: 400;
  }

  /* Now playing's artwork, left out of a box too short for it (CoverBox). */
  @container (max-height: 96px) {
    [data-np-cover] {
      display: none;
    }
  }

  /* One screen without scrolling: the artwork gives up its height first. Only a screen too
     short for the controls alone (a phone on its side) scrolls. */
  @media (max-height: 500px) {
    [data-np-body] {
      overflow-y: auto;
      scrollbar-width: none;
    }
  }

  /* Now playing in the same readable column as the pages, so the title and the volume
     line up under the cover instead of running the whole width. */
  @media (min-width: 720px) and (min-height: 600px) {
    [data-np-body][data-np-body] {
      padding-left: max(24px, calc((100% - 40em) / 2));
      padding-right: max(24px, calc((100% - 40em) / 2));
    }
  }
`;
