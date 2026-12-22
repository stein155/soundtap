// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The design tokens for the app: the values theme/GlobalStyle.ts gives the CSS variables
// (tokens.ts), for the theme the phone is in when the app starts.
import { Appearance, Platform } from 'react-native';
import { initialWindowMetrics } from 'react-native-safe-area-context';

// eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- React Native's style types take a number where the web's take a CSS string
export const css = (value: string): number => value as unknown as number;

const light = {
  bg: '#f9f9f9',
  surface: '#ffffff',
  surface2: '#f0f0f0',
  ink: '#111111',
  ink2: '#333333',
  ink3: '#5e5e5e',
  onInk: '#ffffff',
  accent: '#111111',
  onAccent: '#ffffff',
  switchOn: '#111111',
  surface3: '#e5e5e5',
  logoPlate: '#f1efec',
  blurPlate: '#8d8680',
  accentFill: '#111111',
  onAccentFill: '#ffffff',
  borderStrong: 'rgba(22, 24, 27, 0.14)',
  danger: '#b90000',
  rail: '#f0f0f0',
  thumb: '#ffffff',
  border: 'rgba(22, 24, 27, 0.07)',
  sectionBar: '#ebebeb',
  grip: '#d5d5d5',
  press: 'rgba(17, 17, 17, 0.07)',
  // What a TV's remote has its focus on (ui/Tap.tsx).
  tvLit: 'rgba(17, 17, 17, 0.14)',
  tvLitRound: 'rgba(17, 17, 17, 0.2)',
  warnBg: '#fff4e5',
  warnLine: '#e8b56a',
  warnInk: '#4a3208',
  focus: '#111111',
};

const dark: typeof light = {
  bg: '#121212',
  surface: '#1c1c1e',
  surface2: '#2a2a2c',
  ink: '#ffffff',
  ink2: '#e6e6e6',
  ink3: '#a3a3a3',
  onInk: '#141619',
  accent: '#f2f2f2',
  onAccent: '#111111',
  switchOn: '#8e8e93',
  surface3: '#333333',
  logoPlate: '#cfcbc6',
  blurPlate: '#3a3734',
  accentFill: '#f2f2f2',
  onAccentFill: '#111111',
  borderStrong: 'rgba(238, 240, 243, 0.16)',
  danger: '#ff6b60',
  rail: '#6a6a6c',
  thumb: '#eef0f3',
  border: 'rgba(238, 240, 243, 0.08)',
  sectionBar: '#2a2a2c',
  grip: '#4a4a4c',
  press: 'rgba(255, 255, 255, 0.07)',
  tvLit: 'rgba(255, 255, 255, 0.16)',
  tvLitRound: 'rgba(255, 255, 255, 0.24)',
  warnBg: '#3a2c14',
  warnLine: '#8a6a2e',
  warnInk: '#f6dfb6',
  focus: '#ffffff',
};

export const isDark = Appearance.getColorScheme() === 'dark';

export const color = isDark ? dark : light;

// What dims the page under a layer (--dim).
export const dim = isDark ? 'rgba(0, 0, 0, 0.6)' : 'rgba(17, 17, 17, 0.45)';

// The app has only the screen to pin to, and no sticky place: the element stays where
// it stands. Not its offset either: on a box that is not pinned, React Native moves it by
// that much (a Save bar's pulled the bar 56 points down, behind the dock).
export const fixed = { position: 'absolute' as const };
export const sticky = (_bottom: number | string): Record<string, never> => ({});

// Text only a screen reader reads.
export const readerOnly = {
  position: 'absolute' as const,
  width: 1,
  height: 1,
  overflow: 'hidden' as const,
  opacity: 0,
};

// The web's shadows (--shadow-sm, --shadow, --shadow-lg) as the platform draws one: the
// blur halved to a radius, a spread the app has no word for left out (Android gives
// elevation).
const shade = isDark ? '#000000' : '#1f1814';
export const shadowSm = {
  shadowColor: shade,
  shadowOffset: { width: 0, height: 1 },
  shadowOpacity: isDark ? 0.4 : 0.05,
  shadowRadius: 1,
  elevation: 1,
};
export const shadow = {
  shadowColor: shade,
  shadowOffset: { width: 0, height: 8 },
  shadowOpacity: isDark ? 0.55 : 0.14,
  shadowRadius: 12,
  elevation: 6,
};
// A floating message's shadow and the page dimmed a little all round it, as the web's
// (React Native's box shadow takes a spread, a screen-wide one stands for 100vmax).
export const dimmed = {
  boxShadow: `0 22px 50px -16px rgba(${isDark ? '0, 0, 0, 0.65' : '31, 24, 20, 0.2'}), 0 0 0 4000px rgba(17, 17, 17, 0.25)`,
};
export const shadowLg = {
  shadowColor: shade,
  shadowOffset: { width: 0, height: 22 },
  shadowOpacity: isDark ? 0.65 : 0.2,
  shadowRadius: 25,
  elevation: 12,
};

export const font = 'Montserrat';

// Code and logs, kept as written.
export const mono = { fontFamily: Platform.OS === 'ios' ? 'Menlo' : 'monospace' };

// The device's safe area, as the web's env(safe-area-inset-*): the app draws edge to edge,
// under the status bar and the home indicator, and every screen and sheet keeps clear of
// them by these, as on the web. Read once at start, as a phone held upright.
const edge = initialWindowMetrics?.insets ?? { top: 0, bottom: 0 };
export const insetTop = edge.top;
export const insetBottom = edge.bottom;
export const safeTop = (px: number): number => px + insetTop;
export const safeBottom = (px: number): number => px + insetBottom;
export const safeBottomPad = (px: number, clear: number): number =>
  px + Math.max(0, insetBottom - clear);
export const pullBottom = (px: number): number => -px - insetBottom;

// The docked bars stand in the app's column, under the page: the page ends at their top,
// whatever height they have (a 62 or 64 point player, the speaker bar, the safe area under
// it), where a page padded by the web's 128 px ended a little off it. Nothing to leave
// room for beyond `px` (tokens.ts).
export const docked = {};
export const dockRoom = (px: number): number => px;

export const blurEmptyTint = isDark ? 0 : 1;

export const fade = {};
export const noOutline = {};
export const noAppearance = {};
export const currentColour = (_c: string): Record<string, never> => ({});
export const fadeColours = {};
export const fadeIn = {};
export const easeTransform = {};
export const panY = {};
export const noWrap = {};
export const wrapAnywhere = {};
export const ellipsis = {};
export const wrapNormal = {};
export const normalLeading = undefined;
export const pretty = {};
export const leading = (size: number, ratio: number): number => size * ratio;
export const gutter = 16;
export const bleed = -16;
export const radius = 7;
export const radiusSm = 4;

// The app lays out with React Native's own rules: nothing to undo (tokens.ts).
export const asDiv = {};
export const asTextBlock = {};

export const asInlineBlock = {};
export const asInlineFlex = {};

// Montserrat as one file per weight (app.json embeds them): Android names a font
// after its file, iOS by its PostScript name.
const FONT = {
  400: Platform.OS === 'ios' ? 'Montserrat-Regular' : 'Montserrat_400Regular',
  500: Platform.OS === 'ios' ? 'Montserrat-Medium' : 'Montserrat_500Medium',
  600: Platform.OS === 'ios' ? 'Montserrat-SemiBold' : 'Montserrat_600SemiBold',
  700: Platform.OS === 'ios' ? 'Montserrat-Bold' : 'Montserrat_700Bold',
};
// Android pads a line above and below by the font's own extra room unless told not to: the
// web (and iOS) set a line in the font's height, so without this every line stands taller.
export const weight = (
  w: 400 | 500 | 600 | 700
): { fontFamily: string; includeFontPadding: boolean } => ({
  fontFamily: FONT[w],
  includeFontPadding: false,
});
// The same files, to load at start where the build has not embedded them (Expo Go).
/* eslint-disable @typescript-eslint/no-require-imports, @typescript-eslint/no-unsafe-type-assertion -- Metro hands a bundled file over as an asset number */
export const fontFiles = {
  [FONT[400]]:
    require('@expo-google-fonts/montserrat/400Regular/Montserrat_400Regular.ttf') as number,
  [FONT[500]]:
    require('@expo-google-fonts/montserrat/500Medium/Montserrat_500Medium.ttf') as number,
  [FONT[600]]:
    require('@expo-google-fonts/montserrat/600SemiBold/Montserrat_600SemiBold.ttf') as number,
  [FONT[700]]: require('@expo-google-fonts/montserrat/700Bold/Montserrat_700Bold.ttf') as number,
};
/* eslint-enable @typescript-eslint/no-require-imports, @typescript-eslint/no-unsafe-type-assertion */
// The app has no inheritance of type: text that takes its parent's on the web is the
// regular weight here, which is what the web's parents give it.
export const inheritFont = weight(400);

// No calc() in the app: near enough on a phone's width.
export const widthLess = (px: number): `${number}%` => `${Math.max(80, 100 - px / 4)}%`;

export const appFrame = { flex: 1 };

export const noScrollbar = {};
export const thinScrollbar = {};

export const noLayer = {};

// The app's gutter is fixed (gutter, bleed): nothing to set.
// A note that opens a row's own page, on white right under the bar that holds the title:
// the web's rule for [data-page-body] > [data-note]:first-child (theme/marks.ts).
export const noteIntro = {
  marginBottom: 4,
  marginHorizontal: bleed,
  paddingTop: 14,
  paddingHorizontal: gutter,
  paddingBottom: 22,
  backgroundColor: color.surface,
  fontSize: 14,
  lineHeight: leading(14, 1.5),
  color: color.ink3,
};

// A text input's edge inside its box. Android draws no inset shadow on an input, so the
// app draws a border, and keeps the text where it was by taking the same off the padding.
export const inputEdge = (
  px: number,
  colour: string,
  pad: number
): { borderWidth: number; borderColor: string; paddingHorizontal: number } => ({
  borderWidth: px,
  borderColor: colour,
  paddingHorizontal: pad - px,
});

// A page that is one field stands it off the title.
export const fieldLead = { marginTop: 22 };

export const gutterOf = (_px: number): Record<string, never> => ({});

export const textShade = (
  y: number,
  blur: number,
  alpha: number
): {
  textShadowColor: string;
  textShadowOffset: { width: number; height: number };
  textShadowRadius: number;
} => ({
  textShadowColor: `rgba(0, 0, 0, ${alpha})`,
  textShadowOffset: { width: 0, height: y },
  textShadowRadius: blur,
});

export const ownLayer: never[] = [];

export const underlineOffset = (_px: number): Record<string, never> => ({});

export const pageFilter = (_filter: string): Record<string, never> => ({});

// A box between a page's body and the Save bar at its foot: the app has no selectors to
// find the one that holds a bar (tokens.ts), so each stretches down the page, which shows
// only where a bar sits at its end.
export const toFoot = { flexGrow: 1 };
