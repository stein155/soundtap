// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { line, type IconSpec } from './svg';

const spotify = (disc: string, waves: string): IconSpec => ({
  svg: { viewBox: '0 0 24 24' },
  body: (
    <>
      <circle cx="12" cy="12" r="10" fill={disc} />
      <path
        d="M6.8 9.3c3.7-1 7.3-.7 10.4 1M7.3 12.6c3-.8 5.9-.5 8.6.9M7.8 15.7c2.4-.6 4.6-.4 6.7.7"
        fill="none"
        stroke={waves}
        strokeWidth="1.8"
        strokeLinecap="round"
      />
    </>
  ),
});

export const sourcesIcons = {
  // Spotify's mark in the colours of where it stands: its own green and black, white on
  // the home page's green tile, and green with white waves in the menu. React Native draws
  // no CSS variables, so each is a mark of its own.
  spotifyMark: spotify('#1db954', '#000'),
  spotifyOnGreen: spotify('#fff', '#1db954'),
  spotifyInMenu: spotify('#1ed760', '#fff'),
  // The same without its colour, in the menu's other rows: iOS has no greyscale filter.
  spotifyGrey: spotify('#a7a7a7', '#fff'),
  // TuneIn's own logo, in the colour around it.
  tuneinMark: {
    svg: { className: 'tunein-logo', viewBox: '56 56 200 88', fill: 'currentColor' },
    body: (
      <path d="M95,96.8v4c0,0.4-0.4,0.8-0.8,0.8h-5c-0.2,0-0.4,0.2-0.4,0.4v21.2c0,0.4-0.4,0.8-0.8,0.8h-4c-0.4,0-0.8-0.4-0.8-0.8V102c0-0.2-0.2-0.4-0.4-0.4h-5c-0.4,0-0.8-0.4-0.8-0.8v-4c0-0.4,0.4-0.8,0.8-0.8h16.4C94.6,96,95,96.4,95,96.8zM117,96h-4c-0.4,0-0.8,0.4-0.8,0.8v18.8c0,1.8-1.4,3.2-3.9,3.2c-2.4,0-3.8-1.4-3.8-3.2V96.8c0-0.4-0.4-0.8-0.8-0.8h-4c-0.4,0-0.8,0.4-0.8,0.8v18.8c0,4.8,4,8.8,9.4,8.8c5.5,0,9.5-4,9.5-8.8V96.8C117.8,96.4,117.4,96,117,96zM139.6,96h-4c-0.4,0-0.8,0.4-0.8,0.8v15c0,0.2-0.3,0.3-0.4,0.1l-5.5-15.2c-0.1-0.4-0.4-0.7-1-0.7h-4.8c-0.4,0-0.8,0.4-0.8,0.8v26.4c0,0.4,0.4,0.8,0.8,0.8h4c0.4,0,0.8-0.4,0.8-0.8v-13.8c0-0.2,0.3-0.3,0.4-0.1l5.4,14c0.1,0.3,0.4,0.7,1.1,0.7h4.7c0.4,0,0.8-0.4,0.8-0.8V96.8C140.4,96.4,140,96,139.6,96zM160.3,118.4h-9.5c-0.2,0-0.4-0.2-0.4-0.4v-4.8c0-0.2,0.2-0.4,0.4-0.4h9c0.4,0,0.8-0.4,0.8-0.8v-4c0-0.4-0.4-0.8-0.8-0.8h-9c-0.2,0-0.4-0.2-0.4-0.4V102c0-0.2,0.2-0.4,0.4-0.4h9.3c0.4,0,0.8-0.4,0.8-0.8v-4c0-0.4-0.4-0.8-0.8-0.8h-14.5c-0.4,0-0.8,0.4-0.8,0.8v26.4c0,0.4,0.4,0.8,0.8,0.8h14.7c0.4,0,0.8-0.4,0.8-0.8v-4C161.1,118.8,160.7,118.4,160.3,118.4zM256,59v62c0,1.7-1.3,3-3,3h-69v17c0,1.7-1.3,3-3,3H59c-1.7,0-3-1.3-3-3V79c0-1.7,1.3-3,3-3h119V59c0-1.7,1.3-3,3-3h72C254.7,56,256,57.3,256,59zM178,82H62.5c-0.3,0-0.5,0.2-0.5,0.5v55c0,0.3,0.2,0.5,0.5,0.5h115c0.3,0,0.5-0.2,0.5-0.5V82zM213.8,99.4c0-0.4-0.4-0.8-0.8-0.8h-3.4c-0.2,0-0.4-0.2-0.4-0.4V81.8c0-0.2,0.2-0.4,0.4-0.4h3c0.4,0,0.8-0.4,0.8-0.8v-3.8c0-0.4-0.4-0.8-0.8-0.8h-12.4c-0.4,0-0.8,0.4-0.8,0.8v3.8c0,0.4,0.4,0.8,0.8,0.8h3c0.2,0,0.4,0.2,0.4,0.4v16.4c0,0.2-0.2,0.4-0.4,0.4h-3.4c-0.4,0-0.8,0.4-0.8,0.8v3.8c0,0.4,0.4,0.8,0.8,0.8H213c0.4,0,0.8-0.4,0.8-0.8V99.4zM236.2,76.8c0-0.4-0.4-0.8-0.8-0.8h-4c-0.4,0-0.8,0.4-0.8,0.8v15c0,0.2-0.3,0.3-0.4,0.1l-5.5-15.2c-0.1-0.4-0.4-0.7-1-0.7H219c-0.4,0-0.8,0.4-0.8,0.8v26.4c0,0.4,0.4,0.8,0.8,0.8h4c0.4,0,0.8-0.4,0.8-0.8V89.4c0-0.2,0.3-0.3,0.4-0.1l5.4,14c0.1,0.3,0.4,0.7,1.1,0.7h4.7c0.4,0,0.8-0.4,0.8-0.8V76.8z" />
    ),
  },
  radio: {
    svg: line(),
    body: (
      <>
        <rect x="3.5" y="8" width="17" height="12" rx="2.5" />
        <path d="m7 8 9-4" />
        <circle cx="15.5" cy="14" r="2.5" />
        <path d="M7 12.5h3M7 15.5h3" />
      </>
    ),
  },
  podcast: {
    svg: line('1.8'),
    body: (
      <>
        <rect x="9" y="3" width="6" height="11" rx="3" />
        <path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21M8.5 21h7" />
      </>
    ),
  },
  airplay: {
    svg: line('2'),
    body: (
      <>
        <path d="M5 17H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-1" />
        <path d="m12 15 5 6H7z" />
      </>
    ),
  },
  // A Cast device: a screen with the waves going to it from its corner.
  cast: {
    svg: line('2'),
    body: (
      <>
        <path d="M3 9V6a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-6" />
        <path d="M3 13a7 7 0 0 1 7 7M3 17a3 3 0 0 1 3 3M3 20h.01" />
      </>
    ),
  },
  spotify: {
    svg: { viewBox: '0 0 24 24' },
    body: (
      <>
        <circle cx="12" cy="12" r="10" fill="#1DB954" />
        <path
          d="M7 9.3c3.4-1 7.2-.7 10 1M7.6 12.4c2.8-.8 5.8-.5 8.2.9M8.2 15.3c2.2-.6 4.4-.4 6.3.7"
          fill="none"
          stroke="#fff"
          strokeWidth="1.6"
          strokeLinecap="round"
        />
      </>
    ),
  },
  tv: {
    svg: line('1.7'),
    body: (
      <>
        <rect x="3" y="5" width="18" height="12" rx="2" />
        <path d="M8 20h8" />
      </>
    ),
  },
  bluetooth: {
    svg: line('1.7'),
    body: <path d="m7 7.5 10 9-5 4.5V3l5 4.5-10 9" />,
  },
  // A media server on the network (a NAS, a computer).
  server: {
    svg: line('1.8'),
    body: (
      <>
        <rect x="4" y="3" width="16" height="7" rx="1.5" />
        <rect x="4" y="14" width="16" height="7" rx="1.5" />
        <path d="M8 6.5h.01M8 17.5h.01" strokeWidth="2.4" />
      </>
    ),
  },
  // A stream's link that does not lead to the stream.
  linkOff: {
    svg: line('1.8'),
    body: (
      <>
        <path d="M10 14a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-1 1" />
        <path d="M14 10a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l1-1" />
        <path d="M3 3l18 18" />
      </>
    ),
  },
  note: {
    svg: line('1.8'),
    body: (
      <>
        <path d="M9 18V5l12-2v13" />
        <circle cx="6" cy="18" r="3" />
        <circle cx="18" cy="16" r="3" />
      </>
    ),
  },
  trash: {
    svg: line('1.8'),
    body: (
      <path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a1.5 1.5 0 0 0 1.5 1.4h7A1.5 1.5 0 0 0 17 19l1-12M9 7V4.5h6V7" />
    ),
  },
} satisfies Record<string, IconSpec>;
