// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The design tokens as React Native styles take them. On the web they are the CSS
// variables theme/GlobalStyle.ts sets, so the light and dark theme still come from there;
// tokens.native.ts holds the same values for the app.

// A CSS value React Native's types do not know (calc, env, var); react-native-web passes
// it through as it is. The app's tokens.native.ts gives numbers in their place.
export const css = (value: string): string => value;

export const color = {
  bg: 'var(--bg)',
  surface: 'var(--surface)',
  surface2: 'var(--surface-2)',
  ink: 'var(--ink)',
  ink2: 'var(--ink-2)',
  ink3: 'var(--ink-3)',
  onInk: 'var(--on-ink)',
  accent: 'var(--accent)',
  onAccent: 'var(--on-accent)',
  switchOn: 'var(--switch-on)',
  surface3: 'var(--surface-3)',
  logoPlate: 'var(--logo-plate)',
  blurPlate: 'var(--blur-plate)',
  accentFill: 'var(--accent-fill)',
  onAccentFill: 'var(--on-accent-fill)',
  borderStrong: 'var(--border-strong)',
  danger: 'var(--danger)',
  // Something that went well: the check when it is kept.
  good: 'var(--good)',
  rail: 'var(--rail)',
  thumb: 'var(--thumb)',
  border: 'var(--border)',
  sectionBar: 'var(--section-bar)',
  grip: 'var(--grip)',
  // A row while a finger is on it: the ink, faintly.
  press: 'color-mix(in srgb, var(--ink) 7%, transparent)',
  // What a TV's remote has its focus on: the ink, clearly (ui/Tap.tsx).
  tvLit: 'color-mix(in srgb, var(--ink) 18%, transparent)',
  tvLitRound: 'color-mix(in srgb, var(--ink) 26%, transparent)',
  warnBg: 'var(--warn-bg)',
  warnLine: 'var(--warn-line)',
  warnInk: 'var(--warn-ink)',
  // The ring follows the place it is in: light over a picture (theme/layers.ts and SheetModal/frames.ts set --focus).
  focus: 'var(--focus, var(--ink))',
};

// Pinned to the window, not to what it sits in (the app has only the screen).
export const fixed = { position: 'fixed' };
// Held `bottom` px from the foot of the visible part of its scroller while its place
// scrolls past. The offset belongs to the sticking alone (tokens.native.ts).
export const sticky = (bottom: number | string): { position: string; bottom: number | string } => ({
  position: 'sticky',
  bottom,
});

// Text only a screen reader reads.
export const readerOnly = {
  position: 'absolute',
  width: 1,
  height: 1,
  overflow: 'hidden',
  clip: 'rect(0 0 0 0)',
};

// The web UI's shadows (the CSS variables follow the theme).
export const shadowSm = { boxShadow: 'var(--shadow-sm)' };
export const shadow = { boxShadow: 'var(--shadow)' };
export const shadowLg = { boxShadow: 'var(--shadow-lg)' };
// A floating message's shadow, and the page dimmed a little all round it.
export const dimmed = { boxShadow: 'var(--shadow-lg), 0 0 0 100vmax rgba(17, 17, 17, 0.25)' };

// Code and logs, kept as written.
export const mono = { fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace' };

export const font = "'Montserrat Variable', -apple-system, sans-serif";

// A height or padding plus the device's safe area at that edge.
export const safeTop = (px: number): string => css(`calc(${px}px + env(safe-area-inset-top))`);
export const safeBottom = (px: number): string =>
  css(`calc(${px}px + env(safe-area-inset-bottom))`);
// A height or padding plus the part of the bottom safe area below the phone's home
// indicator: the area less `clear` pixels, never less than nothing.
export const safeBottomPad = (px: number, clear: number): string =>
  css(`calc(${px}px + max(0px, calc(env(safe-area-inset-bottom) - ${clear}px)))`);
// The same, pulled back out: a bar that overlaps the padding below it.
export const pullBottom = (px: number): string =>
  css(`calc(-${px}px - env(safe-area-inset-bottom))`);
export const insetTop = css('env(safe-area-inset-top)');
export const insetBottom = css('env(safe-area-inset-bottom)');

// The docked player and speaker bars: over the foot of the page, pinned to the bottom of
// the app's frame. What scrolls above them leaves room for them under its content
// (dockRoom).
export const docked = { position: 'absolute', left: 0, right: 0, bottom: 0 };
// The room under a page's content that keeps it clear of the docked bars: their 128 px
// (the player's 64 and the speaker bar's, see Dock and SpeakerBar) and the part of the safe
// area the speaker bar pads, plus `px`.
export const dockRoom = (px: number): string => safeBottomPad(128 + px, 16);

// Whether a blurred backdrop with no picture keeps its tint (not on the dark theme).
export const blurEmptyTint = css('var(--blur-empty-tint)');

// The page's side margin (--page-gutter, which a page sets), and the way out through it for
// what runs edge to edge. The app's pages keep 16 points.
export const gutter = css('var(--page-gutter, 16px)');
export const bleed = css('calc(-1 * var(--page-gutter, 0px))');

// Corner radii (--radius, --radius-sm): the same in both themes and on every platform.
// The dim under a layer from the bottom.
export const dim = css('var(--dim)');

export const radius = 7;
export const radiusSm = 4;

// A colour or background that changes eases over --dur-fast, as the web UI's did.
export const fadeColours = {
  transitionProperty: 'background-color, border-color, color',
  transitionDuration: 'var(--dur-fast)',
  transitionTimingFunction: 'var(--ease)',
};

// Opacity eased over --dur-base: content that fades in.
export const fadeIn = {
  transitionProperty: 'opacity',
  transitionDuration: 'var(--dur-base)',
  transitionTimingFunction: 'var(--ease)',
};

// A transform eased over --dur-fast (a thumb that grows while it is held).
export const easeTransform = {
  transitionProperty: 'transform',
  transitionDuration: 'var(--dur-fast)',
  transitionTimingFunction: 'var(--ease)',
};

// Vertical swipes scroll the page; sideways ones are the element's.
export const panY = { touchAction: 'pan-y' };

// A transparent outline just inside a part drawn as a coloured box (a switch and its knob, a
// slider's rail, level and knob): high contrast paints such boxes over in the page's colour
// but draws outlines, so the part still shows there. Elsewhere it draws nothing.
export const contrastEdge = (width: number) =>
  ({
    outlineWidth: width,
    outlineStyle: 'solid',
    outlineColor: 'transparent',
    outlineOffset: -width,
  }) as const;

// Line height as a share of the font size, as CSS's unitless line-height: it follows the
// size when a page sets another. The app's tokens work it out in points.
export const leading = (_size: number, ratio: number): string => css(String(ratio));

// Lines broken so that none is left with one word (text-wrap: pretty).
export const pretty = { textWrap: 'pretty' };

// Cut off with an ellipsis where it runs out of room (the app: numberOfLines).
export const ellipsis = { overflow: 'hidden', textOverflow: 'ellipsis' };

// A block of text (asTextBlock) cut to the lines its numberOfLines gives, with an ellipsis:
// the block's own display would otherwise undo react-native-web's clamp.
export const clamped = { display: '-webkit-box', WebkitBoxOrient: 'vertical', overflow: 'hidden' };

// Wraps after all, where the style it starts from keeps it on one line.
export const wrapNormal = { whiteSpace: 'normal' };

// A long word or link breaks anywhere rather than run off the screen.
export const wrapAnywhere = { overflowWrap: 'anywhere' };

// The line height a font gives itself (line-height: normal).
export const normalLeading = css('normal');

// The colour an icon inside takes (its currentColor) on the web; in the app an icon is
// given its colour.
export const currentColour = (c: string): { color: string } => ({ color: c });

// No outline of the browser's own: the element draws its focus itself.
export const noOutline = { outlineStyle: 'none' };
// No look of the browser's own on a control (a select's arrow): the element draws it.
export const noAppearance = { appearance: 'none' };

// One line of text that does not wrap, without cutting it off.
export const noWrap = { whiteSpace: 'nowrap' };
// One line that keeps its spaces, a leading one too (the app keeps them anyway).
export const keepSpaces = { whiteSpace: 'pre' };

// The pressed fade the web UI's buttons have (a web-only style React Native's types lack).
export const fade = {
  transitionProperty: 'opacity',
  transitionDuration: 'var(--dur-fast)',
  transitionTimingFunction: 'var(--ease)',
};

// Where react-native-web's View differs from a plain <div>: a View does not shrink in a row,
// may get smaller than its content, is positioned and starts a stacking context. A converted
// <div> takes this so the page around it lays out as before.
export const asDiv = {
  flexShrink: 1,
  minWidth: 'auto',
  minHeight: 'auto',
  position: 'static',
  zIndex: 'auto',
};

// Where react-native-web's Text differs from a block of text (<p>, <h3>): it is inline,
// keeps every space and line break, breaks long words and is positioned.
export const asTextBlock = {
  display: 'block',
  whiteSpace: 'normal',
  overflowWrap: 'normal',
  position: 'static',
};

// Where a View stands in for an inline-block or inline-flex box (a <span> that sizes itself
// and sits in a line of text).
export const asInlineBlock = { display: 'inline-block', position: 'static', zIndex: 'auto' };
export const asInlineFlex = { display: 'inline-flex', position: 'static', zIndex: 'auto' };

// Text that takes its font from what it sits in, as a <span> with `font: inherit`.
export const inheritFont = {
  fontFamily: 'inherit',
  fontSize: 'inherit',
  fontWeight: 'inherit',
  lineHeight: 'inherit',
  letterSpacing: 'inherit',
};

// The UI font at a weight. On the web one variable font takes every weight; the app has a
// file per weight (tokens.native.ts).
const WEIGHT = { 400: '400', 500: '500', 600: '600', 700: '700' } as const;
export const weight = (
  w: 400 | 500 | 600 | 700
): { fontFamily: string; fontWeight: '400' | '500' | '600' | '700' } => ({
  fontFamily: font,
  fontWeight: WEIGHT[w],
});

// The full width less a margin, for a box that must keep clear of the edges.
export const widthLess = (px: number): string => css(`calc(100% - ${px}px)`);

// The app's frame: one viewport tall (so only the middle scrolls and the dock stays at the
// bottom), and in a wide window the same column as Stockholm's wide layout.
export const appFrame = {
  width: '100%',
  maxWidth: css('var(--shell-max)'),
  height: css('var(--app-h)'),
  marginHorizontal: 'auto',
};

// A thin scroll bar, faint on the page.
export const thinScrollbar = {
  scrollbarWidth: 'thin',
  scrollbarColor: 'rgba(31, 24, 20, 0.12) transparent',
};

// No scroll bar drawn: the page scrolls by touch, wheel and keys.
export const noScrollbar = { scrollbarWidth: 'none' };

// A wheel of numbers: it comes to rest on one of them, and leaves the page where it is at
// either end (the app: snapToInterval).
export const wheel = { scrollSnapType: 'y mandatory', overscrollBehavior: 'contain' };
export const wheelItem = { scrollSnapAlign: 'center' };

// No layer of its own: react-native-web lifts a scroller onto one (translateZ) and makes it
// a stacking context (z-index 0), and Chrome then draws its text a shade differently.
export const noLayer = { transform: 'none', zIndex: 'auto' };

// Sets the page's side margin (--page-gutter) for what sits in it.
// A note that opens a row's own page: the web styles it by its place (theme/marks.ts).
export const noteIntro = {};
// A text input's edge inside its box (tokens.native.ts draws a border instead), edged as
// well for high contrast, which drops the shadow.
export const inputEdge = (
  px: number,
  colour: string,
  pad: number
): { boxShadow: string; paddingHorizontal: number } & Partial<ReturnType<typeof contrastEdge>> => ({
  boxShadow: `inset 0 0 0 ${String(px)}px ${colour}`,
  paddingHorizontal: pad,
  ...(px > 0 ? contrastEdge(px) : {}),
});
// A page that is one field stands it off the title.
export const fieldLead = { marginTop: 22 };
export const gutterOf = (px: number): Record<string, string> => ({ '--page-gutter': `${px}px` });

// A soft shadow under light text over a picture: y offset and blur in px, black at alpha.
export const textShade = (y: number, blur: number, alpha: number): Record<string, string> => ({
  textShadow: `0 ${y}px ${blur}px rgb(0 0 0 / ${Math.round(alpha * 100)}%)`,
});

// Its own compositing layer, as a transform to put after the others.
export const ownLayer = [{ translateZ: 0 }];

// How far below the text a link's underline sits.
export const underlineOffset = (px: number): Record<string, number> => ({
  textUnderlineOffset: px,
});

// A CSS filter the page draws; the app draws its own (a picture's blur, ui/Picture).
export const pageFilter = (filter: string): Record<string, string> => ({ filter });

// A box between a page's body and the Save bar at its foot (a row's own page): the web's
// stylesheet stretches it when it holds one ([data-sheet-body] :has([data-save-bar]),
// theme/marks.ts).
export const toFoot = {};
