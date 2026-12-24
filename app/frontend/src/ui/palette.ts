// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's colours in both themes, the values theme/GlobalStyle.ts gives the web's CSS
// variables. The app takes one of the two at start (tokens.native.ts); a widget on the home
// screen is drawn in both and Android shows the one that fits (native/widget).
export const light = {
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
  good: '#1a7f37',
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

export const dark: typeof light = {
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
  good: '#4cc26a',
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

// The same in both themes.

// The scenes' cards (organisms/Scenes), dark enough for the white text on them.
export const sceneCards = [
  '#a35a12',
  '#227a5d',
  '#c43a75',
  '#3b3f8f',
  '#1f6f8b',
  '#8a2f2f',
  '#6b3fa0',
  '#5c6b1e',
] as const;
export const onSceneCard = '#ffffff';

// The disc under a speaker's drawing on the dark theme: a shade lighter than the surface, so
// the lifted drawing stands out (molecules/ModelArt, and the widgets' copy of it).
export const liftedDisc = '#3a3a3e';
