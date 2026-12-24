// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What the iPhone's widgets are handed to draw. iOS draws them outside the app, in an engine
// of their own that has neither the app's code nor its storage: everything they show is worked
// out before (screen.ios.ts), as plain values.

// The widgets' names in widget-config.js.
export const WIDGETS = ['presets', 'player'] as const;

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions -- an interface has no index signature, which Voltra asks for
export type Station = {
  name: string;
  // The picture as data, over the letters and colour that show without one.
  cover: string | null;
  mark: string;
  colour: string;
};

// A speaker, at the moment it was asked.
// eslint-disable-next-line @typescript-eslint/consistent-type-definitions -- an interface has no index signature, which Voltra asks for
export type Drawn = {
  name: string;
  model: string;
  presets: (Station | null)[];
  // The preset that plays or starts, counted from 0; -1 for none.
  active: number;
  // What plays; null shows the speaker instead.
  playing: Station | null;
  starting: boolean;
  line: string;
  // The symbol of an input, in place of a cover.
  input: string | null;
  // The bar's button, by its symbol; null when there is nothing to stop or resume.
  button: string | null;
  at: number;
};

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions -- an interface has no index signature, which Voltra asks for
export type Shown = {
  // By their ids; `usual` is the one for a widget nobody chose one for (view.ts).
  speakers?: Record<string, Drawn>;
  usual?: string;
  // What a widget says without a speaker, and on an empty preset.
  none?: string;
  empty?: string;
  connecting?: string;
};

// iOS does not run the app by the clock, so what plays is true for a while only: half an hour
// after it was asked, as long as Android waits to ask again, a widget shows the speaker instead.
// A station that starts is asked again within seconds, unless iOS stopped the app before.
const PLAYING_MS = 30 * 60_000;
const STARTING_MS = 20_000;

// The moments a widget looks different without anything new from the app.
export const changes = ({ speakers }: Shown): number[] =>
  Object.values(speakers ?? {}).flatMap(({ at, playing, starting }) => {
    if (playing === null) return [];
    return starting ? [at + STARTING_MS, at + PLAYING_MS] : [at + PLAYING_MS];
  });

// A speaker as it still holds at `now`.
export function heldAt(drawn: Drawn, now: number): Drawn {
  if (drawn.playing === null) return drawn;
  if (now >= drawn.at + PLAYING_MS) {
    return { ...drawn, playing: null, starting: false, active: -1, line: drawn.model };
  }
  return now >= drawn.at + STARTING_MS ? { ...drawn, starting: false } : drawn;
}

// What a tap was on. Voltra hands the app only the button's id, so it is all in there.
export type Tap =
  { on: 'preset'; index: number; speaker: string } | { on: 'button' | 'refresh'; speaker: string };

export const tapId = (tap: Tap): string => JSON.stringify(tap);

export function tapOf(id: string): Tap | null {
  try {
    // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- checked below
    const tap = JSON.parse(id) as Partial<Record<'on' | 'index' | 'speaker', unknown>> | null;
    const { on, index, speaker } = tap ?? {};
    if (typeof speaker !== 'string') return null;
    if (on === 'preset' && typeof index === 'number') return { on, index, speaker };
    return on === 'button' || on === 'refresh' ? { on, speaker } : null;
  } catch {
    return null;
  }
}

// The speaker's drawing, by the name it is kept under for the widgets.
export const artKey = (model: string, lifted: boolean): string =>
  `speaker-${model.replace(/[^A-Za-z0-9]+/gu, '-')}-${lifted ? 'dark' : 'light'}`;
