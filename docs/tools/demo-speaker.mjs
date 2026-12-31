// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The demo speakers: four rooms with invented music, and SoundTap's API as the web UI uses it.
// demo-server.mjs serves them over HTTP for the README screenshots and the end-to-end tests;
// demo-page.mjs runs them inside the page for the website's demo (/demo/), where there is no
// server to ask. No dependencies but demo-podcasts.mjs, and nothing of Node's or the browser's.
//
// They keep what the page changes: a preset plays, a volume stays, a setting holds, until
// reset().
import { demoPodcasts } from "./demo-podcasts.mjs";

// Where the drawn logos and covers are: the server draws them at /api/demo, the website has
// them as files beside this one (build-demo.mjs).
const ART =
  typeof window === "undefined"
    ? "/api/demo"
    : new URL("art", import.meta.url).href;

const STATIONS = [
  ["s1", "Radio Paradise", "Eclectic mix, no ads", "#c8553d"],
  ["s2", "KEXP 90.3 FM", "Where the music matters", "#e0a030"],
  ["s3", "NPO Radio 2", "Het beste van toen en nu", "#3d6fc8"],
  ["s4", "FIP", "Radio France", "#d94f8a"],
  ["s5", "Jazz24", "Essential jazz", "#2f9c78"],
  ["s6", "SomaFM Groove Salad", "Ambient and downtempo", "#6a5acd"],
  ["s7", "Radio Swiss Jazz", "Jazz around the clock", "#2a8fa8"],
  ["s8", "NTS 1", "Radio from the underground", "#444444"],
].map(([tuneInId, name, tagline, color]) => ({
  tuneInId,
  name,
  tagline,
  color,
}));
const logo = (s) => `${ART}/logo/${s.tuneInId}.svg`;
const initials = (s) =>
  s.name
    .replace(/[^A-Za-z0-9 ]/g, "")
    .split(" ")
    .slice(0, 2)
    .map((w) => w[0])
    .join("");
const logoSvg = (s) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="${s.color}"/><text x="32" y="41" font-family="sans-serif" font-weight="700" font-size="26" text-anchor="middle" fill="#fff">${initials(s)}</text></svg>`;

// Invented library, drawn by artSvgFor: no real covers or account data in the README.
const hue = (seed) =>
  [...seed].reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 360, 7);
const artSvgFor = (seed) => {
  const h = hue(seed);
  const c = (dh, s, l) => `hsl(${(h + dh) % 360},${s}%,${l}%)`;
  const svg = (body) =>
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400">${body}</svg>`;
  const sky = (top, bottom) =>
    `<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${top}"/><stop offset="1" stop-color="${bottom}"/></linearGradient></defs><rect width="400" height="400" fill="url(#g)"/>`;
  // One picture per motif, picked by the seed: a sunrise for the track that plays, then
  // waves, mountains, a record, rings and stripes. Drawn here, so no real cover is shown.
  const rays = (cx, cy, n, r1, r2, colour) =>
    Array.from({ length: n }, (_, i) => {
      const a = (i / n) * Math.PI * 2;
      return `<line x1="${cx + Math.cos(a) * r1}" y1="${cy + Math.sin(a) * r1}" x2="${cx + Math.cos(a) * r2}" y2="${cy + Math.sin(a) * r2}" stroke="${colour}" stroke-width="10" stroke-linecap="round"/>`;
    }).join("");
  const motifs = [
    () =>
      sky("#ffcf6b", "#f2734f") +
      `<circle cx="200" cy="250" r="92" fill="#fff4c9"/>${rays(200, 250, 14, 112, 150, "#fff4c9")}` +
      `<path d="M0 290 Q100 250 200 290 T400 285 V400 H0Z" fill="#e0533f"/><path d="M0 330 Q120 300 230 335 T400 330 V400 H0Z" fill="#b8393a"/>`,
    () =>
      sky(c(190, 60, 62), c(220, 55, 30)) +
      [0, 1, 2, 3]
        .map(
          (i) =>
            `<path d="M0 ${200 + i * 45} Q50 ${180 + i * 45} 100 ${200 + i * 45} T200 ${200 + i * 45} T300 ${200 + i * 45} T400 ${200 + i * 45} V400 H0Z" fill="#fff" fill-opacity="${0.12 + i * 0.08}"/>`,
        )
        .join("") +
      `<circle cx="300" cy="110" r="40" fill="#fff" fill-opacity=".85"/>`,
    () =>
      sky(c(20, 55, 70), c(260, 40, 35)) +
      `<path d="M0 300 L110 150 L180 240 L260 120 L400 300 V400 H0Z" fill="${c(250, 35, 28)}"/><path d="M260 120 L290 160 L270 165 L250 150Z" fill="#fff" fill-opacity=".8"/><path d="M0 340 L150 250 L260 330 L400 260 V400 H0Z" fill="${c(240, 40, 18)}"/>`,
    () =>
      `<rect width="400" height="400" fill="${c(0, 55, 55)}"/><circle cx="200" cy="200" r="150" fill="#141414"/>` +
      [125, 110, 95, 80]
        .map(
          (r) =>
            `<circle cx="200" cy="200" r="${r}" fill="none" stroke="#2a2a2a" stroke-width="2"/>`,
        )
        .join("") +
      `<circle cx="200" cy="200" r="48" fill="${c(30, 70, 62)}"/><circle cx="200" cy="200" r="6" fill="#141414"/>`,
    () =>
      `<rect width="400" height="400" fill="${c(300, 45, 22)}"/>` +
      [180, 140, 100, 60]
        .map(
          (r, i) =>
            `<circle cx="${130 + i * 20}" cy="${270 - i * 20}" r="${r}" fill="${c(i * 40, 70, 55 + i * 6)}"/>`,
        )
        .join(""),
    () =>
      `<rect width="400" height="400" fill="${c(0, 30, 92)}"/>` +
      [0, 1, 2, 3, 4, 5, 6]
        .map(
          (i) =>
            `<rect x="${-40 + i * 70}" y="-40" width="34" height="480" fill="${c(i * 25, 65, 50)}" transform="rotate(20 200 200)"/>`,
        )
        .join(""),
  ];
  const pick = seed === "Sun" ? 0 : 1 + (h % (motifs.length - 1));
  return svg(motifs[pick]());
};
const covers = new Map(); // a cover's file name -> what it is drawn from
const coverOf = (seed) => {
  const name = seed.toLowerCase().replace(/\W+/g, "-");
  covers.set(name, seed);
  return `${ART}/cover/${name}.svg`;
};
const artist = (name) => ({
  uri: `spotify:artist:${name.toLowerCase().replace(/\W/g, "")}`,
  name,
  artwork: coverOf(name),
});
const ARTISTS = [
  "Ada Lindqvist",
  "The Harbour Lights",
  "Noor & Mats",
  "Blue Meridian",
  "Kaito Sand",
  "Velvet Ferry",
].map(artist);
const TRACKS = [
  ["Slow Tide", 0],
  ["Paper Lanterns", 1],
  ["Second Summer", 2],
  ["Northern Line", 3],
  ["Quiet Engines", 4],
  ["Long Way Round", 5],
  ["Glasshouse", 0],
  ["After the Rain", 3],
].map(([name, a]) => ({
  uri: `spotify:track:${name.toLowerCase().replace(/\W/g, "")}`,
  name,
  artists: [{ uri: ARTISTS[a].uri, name: ARTISTS[a].name }],
  album: { uri: `spotify:album:${a}`, name: `${ARTISTS[a].name} Sessions` },
  artwork: coverOf(name),
  durationMs: 184000 + name.length * 9000,
}));
const PLAYLISTS = [
  "Sunday Morning",
  "Late Night Jazz",
  "Kitchen Disco",
  "Deep Focus",
  "Road Trip",
  "Rainy Day",
].map((name) => ({
  uri: `spotify:playlist:${name.toLowerCase().replace(/\W/g, "")}`,
  name,
  owner: "SoundTap",
  artwork: coverOf(name),
  total: TRACKS.length,
}));
// An album per artist, with every song of the demo on it.
const ALBUMS = ARTISTS.map((a, i) => ({
  uri: `spotify:album:${i}`,
  name: `${a.name} Sessions`,
  artists: [{ uri: a.uri, name: a.name }],
  artwork: coverOf(`${a.name} Sessions`),
  releaseDate: String(2016 + i),
}));
const spotifyRecent = [
  ...PLAYLISTS.slice(0, 3).map((p) => ({
    kind: "playlist",
    uri: p.uri,
    name: p.name,
    artwork: p.artwork,
  })),
  ...ARTISTS.slice(0, 2).map((a) => ({
    kind: "artist",
    uri: a.uri,
    name: a.name,
    artwork: a.artwork,
  })),
];

// "offline" stands for Spotify not answering searches, to see what the page says then.
function spotifySearch(q) {
  const has = (...names) =>
    names.some((name) => name.toLowerCase().includes(q.toLowerCase()));
  if (q.toLowerCase() === "offline")
    return { failed: 503, error: "spotify_search_unavailable" };
  return {
    tracks: TRACKS.filter((t) => has(t.name, t.artists[0].name)),
    artists: ARTISTS.filter((a) => has(a.name)),
    albums: ALBUMS.filter((a) => has(a.name)),
    playlists: PLAYLISTS.filter((p) => has(p.name)),
  };
}

function spotify(path, q) {
  if (path === "/api/spotify/status") {
    return {
      available: true,
      authenticated: true,
      connected: true,
      reauthRequired: false,
      state: "connected",
    };
  }
  if (path === "/api/spotify/me/playlists")
    return { items: PLAYLISTS, total: PLAYLISTS.length };
  if (path === "/api/spotify/me/tracks")
    return { items: TRACKS, total: TRACKS.length };
  if (path === "/api/spotify/me/recent") return spotifyRecent;
  if (path === "/api/spotify/me/following") return ARTISTS;
  if (path === "/api/spotify/search") return spotifySearch(q);
  const album = path.match(/^\/api\/spotify\/albums\/([^/]+)$/);
  if (album) {
    const a = ALBUMS[Number(album[1])] ?? ALBUMS[0];
    return { ...a, total: TRACKS.length, tracks: TRACKS };
  }
  const list = path.match(/^\/api\/spotify\/playlists\/([^/]+)$/);
  if (list) {
    const p =
      PLAYLISTS.find((x) => x.uri.endsWith(`:${list[1]}`)) ?? PLAYLISTS[0];
    return { ...p, tracks: TRACKS };
  }
  const art = path.match(/^\/api\/spotify\/artists\/([^/]+)$/);
  if (art) {
    return {
      artist: ARTISTS.find((x) => x.uri.endsWith(`:${art[1]}`)) ?? ARTISTS[0],
      topTracks: TRACKS,
      albums: ALBUMS.filter((x) =>
        x.artists.some((a) => a.uri.endsWith(`:${art[1]}`)),
      ),
      playlists: PLAYLISTS.slice(0, 2),
    };
  }
  return null;
}

const DEVICES = [
  {
    id: "woonkamer",
    name: "Woonkamer",
    ip: "192.168.1.20",
    model: "ST10",
    online: true,
    self: true,
  },
  {
    id: "keuken",
    name: "Keuken",
    ip: "192.168.1.21",
    model: "ST20",
    online: true,
    self: false,
  },
  {
    id: "slaapkamer",
    name: "Slaapkamer",
    ip: "192.168.1.22",
    model: "WLA",
    online: true,
    self: false,
  },
  {
    id: "tv",
    name: "TV",
    ip: "192.168.1.23",
    model: "ST300",
    online: true,
    self: false,
  },
];
// What Add speaker finds: a speaker that still runs Bose's software, a SoundTouch 30, not
// tested yet. Installing on it takes a moment; it then joins the household and asks whether
// sound and network work.
const STOCK = {
  name: "Zolder",
  type: "SoundTouch 30",
  deviceID: "A0F6FD000030",
  ip: "192.168.1.24",
  untested: true,
};
const VOLUMES = { woonkamer: 28, keuken: 18, slaapkamer: 0, tv: 22 };
// What /api/wifi/scan finds from the setup access point.
const SURVEY = [
  { ssid: "HomeNet", signal: "excellent", secure: true },
  { ssid: "Neighbours", signal: "fair", secure: true },
  { ssid: "Café Guest", signal: "poor", secure: false },
];
// What the speakers played before, newest first.
const startRecent = () =>
  STATIONS.slice(2, 8).map((s, i) => ({
    source: "TUNEIN",
    name: s.name,
    location: `/v1/playback/station/${s.tuneInId}`,
    art: logo(s),
    stoppedAt: `2026-11-0${8 - i}T17:30:00Z`,
  }));
const startPresets = () =>
  STATIONS.slice(0, 6).map((s, i) => ({
    slot: i + 1,
    source: "TUNEIN",
    name: s.name,
    stationId: s.tuneInId,
    location: "",
    logo: logo(s),
  }));
const NOW = {
  woonkamer: {
    source: "TUNEIN",
    station: "Radio Paradise",
    stationId: "s1",
    location: "/v1/playback/station/s1",
    logo: logo(STATIONS[0]),
    track: "Up Till Dawn (On The Move)",
    artist: "Lucas & Steve",
    playStatus: "PLAY_STATE",
    art: coverOf("Sun"),
  },
  keuken: {
    source: "TUNEIN",
    station: "Jazz24",
    stationId: "s5",
    location: "/v1/playback/station/s5",
    logo: logo(STATIONS[4]),
    track: "Take Five",
    artist: "The Dave Brubeck Quartet",
    playStatus: "PLAY_STATE",
    art: "",
  },
  slaapkamer: { source: "STANDBY" },
  tv: { source: "STANDBY" },
};
const station = (s) => ({
  type: "audio",
  item: "station",
  guide_id: s.tuneInId,
  text: s.name,
  subtext: s.tagline,
  image: logo(s),
  locale: "en-US",
});
const settings = {
  model: "ST10",
  language: "en",
  host: "woonkamer.local",
  bass: { actual: 0, min: -9, max: 0, default: 0 },
  integrations: { airplay: true, spotify: true },
  // The rest of a complete /api/settings answer (app/frontend/src/test/settings.ts).
  autoOff: 0,
  auxName: "",
  mqtt: {
    enabled: true,
    host: "broker.local",
    port: 1883,
    username: "",
    hasPassword: false,
    baseTopic: "soundtap",
    discoveryPrefix: "homeassistant",
    tls: false,
  },
  hasDisplay: false,
  display: { clockOff: false, hour12: false, timezone: "" },
  alarm: { enabled: false, time: "07:00", slot: 1 },
  alarms: [],
  multiroom: { keepGroups: false, syncVolume: false },
};
// Adds, changes or deletes an alarm of `dev`, and keeps them in the order of their times.
function setAlarm(dev, id, method, sent) {
  const alarm = { ...sent, id: id ?? `a${Date.now()}` };
  const rest = (alarms[dev] ?? []).filter((a) => a.id !== alarm.id);
  if (method !== "DELETE") rest.push(alarm);
  alarms[dev] = rest.sort((a, b) => a.time.localeCompare(b.time));
  return alarm;
}
// Starts a scene: the first of its speakers that answers plays, the others with it, each at
// its own volume; a speaker that is off the network is named.
function startScene(id) {
  const { item, rooms } = scenes.find((s) => s.id === id) ?? { rooms: [] };
  const answers = (room) => devices.some((d) => d.id === room.id && d.online);
  const [first, ...rest] = rooms.filter(answers);
  if (first) {
    delete leaders[first.id];
    playItem(first.id, item);
    for (const room of rest) leaders[room.id] = first.id;
    for (const room of [first, ...rest]) {
      volumes[room.id] = room.volume;
      push(room.id);
    }
  }
  return {
    rooms: rooms.map((room) => ({
      id: room.id,
      name: room.name,
      state: answers(room) ? "playing" : "offline",
    })),
  };
}
// Adds, changes or deletes a scene; a deleted one leaves the presets it was on too.
function setScene(id, method, sent) {
  const scene = { ...sent, id: id ?? `s${Date.now()}` };
  const at = scenes.findIndex((s) => s.id === scene.id);
  if (method === "DELETE") {
    scenes = scenes.filter((s) => s.id !== id);
    const other = (p) => p.source !== "SCENE" || p.location !== id;
    for (const dev in presets) presets[dev] = presets[dev].filter(other);
    revision += 1;
  } else if (at < 0) scenes.push(scene);
  else scenes[at] = scene;
  return scene;
}
// What only the SoundTouch 300 has: its bass module and rears, its tone and its TV settings.
const SOUNDBAR = {
  bassPaired: true,
  bassConnected: true,
  rearsPaired: true,
  rearsConnected: true,
};
const level = (value) => ({ value, min: -10, max: 10, step: 1 });
const TONE = {
  bass: level(2),
  treble: level(0),
  centre: level(1),
  rear: level(-2),
};
const SOUNDBAR_CHOICES = {
  "audio-mode": "dialog",
  "cec-mode": "on",
  "hdmi-input": "1",
};
// What the page changes; reset() puts it back.
let devices;
let volumes;
let muted; // speaker id -> true while muted; its volume stays the level it returns to
let joined;
let leaders; // follower id -> the id of the speaker it plays along with
let offer; // whether the speakers offer a newer release (offerUpdate)
let updating; // speaker id -> true once asked to update
let presets; // speaker id -> its presets, the same six at the start
let revision; // counts the presets' changes: the live stream carries it
let now; // speaker id -> what it plays
let place; // speaker id -> how far into a Spotify song it was, and since when it plays on
let modes; // speaker id -> Spotify's shuffle and repeat
let liked; // the Spotify songs marked as liked
let recent; // speaker id -> what it played before
let favorites; // speaker id -> its favorites
let sleep; // speaker id -> its sleep timer
let channels; // speaker id -> the channel it plays of a stereo source
let choices; // speaker id -> the settings changed on it
let bar; // the soundbar's tone, lip-sync and choices
let untested; // speaker id -> true on a model SoundTap was not tested on
let trials; // speaker id -> when it goes back by itself, while it waits for an answer
let sounds; // the speakers that played the test sound
let pressed; // whether somebody holds a key on the speaker when asked
let pressEnded; // how the latest wait for that key ended, as /api/version says it
let podcasts; // the household's, the same on every speaker
let installs; // what POST /api/stock/{id} was sent
let alarms; // speaker id -> its alarms
let others; // speaker id -> the other Snapcast devices on its list (addOthers)
// The first speaker wakes on workdays, and later at the weekend.
const startAlarms = () => [
  {
    id: "work",
    name: "Work",
    enabled: true,
    time: "07:00",
    days: [1, 2, 3, 4, 5],
    slot: 1,
    volume: 20,
  },
  { id: "sleep", enabled: false, time: "09:30", days: [6, 7], slot: 2 },
];
let scenes; // the household's: every speaker has them all
const roomOf = (id, volume) => ({
  id,
  name: DEVICES.find((d) => d.id === id).name,
  volume,
});
const radio = (s) => ({
  source: "TUNEIN",
  name: s.name,
  location: s.tuneInId,
  art: logo(s),
});
const startScenes = () => [
  {
    id: "morning",
    name: "Good morning",
    item: radio(STATIONS[2]),
    rooms: [roomOf("woonkamer", 10), roomOf("keuken", 10)],
  },
  {
    id: "party",
    name: "Party",
    item: {
      source: "SPOTIFY",
      name: PLAYLISTS[2].name,
      location: PLAYLISTS[2].uri,
      art: PLAYLISTS[2].artwork,
    },
    rooms: DEVICES.map((d, i) => roomOf(d.id, 24 + 2 * i)),
  },
  {
    id: "dinner",
    name: "Dinner",
    item: radio(STATIONS[6]),
    rooms: [roomOf("keuken", 24)],
  },
];
let inBox = [STOCK]; // the speakers Add speaker can find
export function reset() {
  const each = (value) =>
    Object.fromEntries(DEVICES.map((d) => [d.id, value(d.id)]));
  devices = DEVICES.map((d) => ({ ...d }));
  volumes = { ...VOLUMES };
  muted = {};
  joined = null;
  leaders = {};
  offer = false;
  updating = {};
  presets = each(startPresets);
  revision = 0;
  now = { ...NOW };
  place = {};
  modes = each(() => ({ shuffle: false, repeat: "off" }));
  liked = new Set();
  recent = each(startRecent);
  favorites = each(() => []);
  sleep = {};
  others = {};
  channels = {};
  choices = {};
  bar = { tone: TONE, ms: 40, ...SOUNDBAR_CHOICES };
  untested = {};
  trials = {};
  sounds = [];
  pressed = true;
  pressEnded = undefined;
  podcasts = demoPodcasts(coverOf);
  installs = [];
  alarms = { [DEVICES[0].id]: startAlarms() };
  scenes = startScenes();
}
reset();

// The speaker is of a model SoundTap was not tested on, just installed: it asks whether sound
// and network work, with 23 hours and a bit left of the day it waits for an answer.
export function onTrial(dev) {
  untested[dev] = true;
  trials[dev] = Date.now() + 23.5 * 3600 * 1000;
}
// Nobody holds a key on the speaker: going back is refused.
export function noPress() {
  pressed = false;
}
// Whether somebody holds a key now that a request waits for one; /api/version tells after.
export function askPress() {
  pressEnded = pressed ? "confirmed" : "expired";
  return pressed;
}

// Gives the speakers other names, in the order of DEVICES: the website's demo names the rooms
// in the visitor's language. Add speaker finds none there.
export function nameRooms(names) {
  inBox = [];
  names.slice(0, DEVICES.length).forEach((name, i) => {
    DEVICES[i].name = name;
  });
  reset();
}
// Another speaker answers to soundtap.local from now on.
export function serveFrom(id) {
  for (const d of devices) d.self = d.id === id;
}
// One speaker is unplugged, or back.
export function unplug(id) {
  for (const d of devices) if (d.id === id) d.online = !d.online;
}
// A phone with the Snapcast app plays along with the first speaker, and a computer that ran
// snapclient left a while ago: the Group page's other devices.
export function addOthers() {
  const dev = DEVICES[0].id;
  const other = (id, name, over) => ({
    id,
    kind: "snapcast",
    name,
    host: name,
    ip: "",
    percent: 35,
    muted: false,
    groupId: dev,
    current: false,
    member: true,
    connected: true,
    latency: 0,
    ...over,
  });
  others[dev] = [
    other("demo-phone", "Telefoon"),
    other("demo-pc", "werkkamer-pc", {
      member: false,
      muted: true,
      connected: false,
      groupId: "demo-pc",
      lastSeenAgo: 600,
    }),
  ];
}
// What the page asks of an other device: in the group or out, its volume, or forget it.
function setOther(dev, id, what, method, sent) {
  const list = others[dev] ?? [];
  const d = list.find((x) => x.id === id);
  if (!d) return {};
  if (method === "DELETE" && !d.connected)
    others[dev] = list.filter((x) => x !== d);
  if (what === "membership") {
    d.member = Boolean(sent.member);
    d.muted = !d.member;
  }
  if (what === "volume") Object.assign(d, sent);
  return {};
}
export function offerUpdate() {
  offer = true;
}
// What the page has sent, for the tests.
export const sentSoFar = () => ({
  volumes,
  joined,
  names: Object.fromEntries(devices.map((d) => [d.id, d.name])),
  updating,
  sounds,
  trials: Object.keys(trials),
  installs,
});

// The speakers playing along with `dev`, as its snapserver lists them.
const followers = (dev) =>
  Object.entries(leaders)
    .filter(([, lead]) => lead === dev)
    .map(([id]) => {
      const d = devices.find((x) => x.id === id);
      const client = {
        id,
        name: d.name,
        host: `${id}.local`,
        ip: d.ip,
        percent: volumes[id] ?? 0,
      };
      return {
        ...client,
        kind: "soundtap",
        muted: false,
        groupId: dev,
        deviceId: id,
        current: false,
        member: true,
        connected: true,
      };
    })
    .concat(others[dev] ?? []);

// How far into its song a speaker is: it goes on while it plays, and starts over at the end.
function position(dev) {
  const { at = 0, since = null } = place[dev] ?? {};
  const { durationMs } = now[dev];
  const played = since === null ? at : at + Date.now() - since;
  return { positionMs: played % durationMs, durationMs, seekable: true };
}

// How the install on Zolder goes: Bose's own status, its clock, and whether SoundTap answers.
function stock(url) {
  if (url.searchParams.has("clock"))
    return {
      xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>`,
    };
  if (url.searchParams.has("restart")) return { done: true, name: STOCK.name };
  return {
    xml: `<state>${installs.length > 0 ? "COMPLETED" : "IDLE"}</state>`,
  };
}

const conflict = { failed: 409, error: "not on trial", code: "conflict" };

// The answers of a speaker on trial (ADR 0146).
async function answerTrial(path, dev, sent) {
  if (!trials[dev]) return conflict;
  if (path === "/api/trial/sound") {
    sounds.push(dev);
    return { status: "playing" };
  }
  if (path === "/api/trial") {
    if (sent.works !== true)
      return { failed: 400, error: "works must be true", code: "bad_request" };
    delete trials[dev];
    return { status: "confirmed" };
  }
  // Going back waits for a key held on the speaker.
  await new Promise((resolve) => setTimeout(resolve, 1500));
  if (!pressed)
    return {
      failed: 403,
      error: "no key was held on the speaker",
      code: "not_confirmed",
    };
  delete trials[dev];
  devices = devices.filter((d) => d.id !== dev);
  return { status: "going_back" };
}

function installStock(sent) {
  if (sent.confirm !== true || sent.untested !== true)
    return {
      failed: 400,
      error: "untested model: confirm it",
      code: "confirm_required",
    };
  installs.push(sent);
  devices.push({
    id: STOCK.deviceID,
    name: STOCK.name,
    ip: STOCK.ip,
    model: "ST30",
    online: true,
    self: false,
  });
  onTrial(STOCK.deviceID);
  return { status: "ok" };
}

// A GET of `path` on speaker `dev`: the answer, or null for a 404.
function api(path, dev, url) {
  if (path === "/api/devices") return { devices };
  if (path === "/api/stock") return installs.length > 0 ? [] : inBox;
  if (path === `/api/stock/${STOCK.deviceID}`) return stock(url);
  if (path === "/api/trial")
    return {
      active: !!trials[dev],
      secondsLeft: trials[dev]
        ? Math.max(0, Math.round((trials[dev] - Date.now()) / 1000))
        : 0,
    };
  if (path === "/api/now") return now[dev] ?? { source: "STANDBY" };
  if (path === "/api/volume")
    return { volume: volumes[dev] ?? 0, muted: muted[dev] === true };
  if (path === "/api/presets") return presets[dev] ?? [];
  if (path === "/api/scenes") return { scenes };
  if (path === "/api/sleep") return sleep[dev] ?? { minutes: 0, endsAt: "" };
  if (path === "/api/user-sources") return [];
  if (path === "/api/favorites") return favorites[dev] ?? [];
  if (path === "/api/recent") return recent[dev] ?? [];
  if (path === "/api/channel") return { channel: channels[dev] ?? "stereo" };
  if (path === "/api/wifi/saved")
    return { networks: [{ id: "aG9tZQ==", ssid: "Home" }] };
  const song = now[dev]?.source === "SPOTIFY" ? now[dev] : null;
  if (path.startsWith("/api/podcasts")) return podcasts.get(path, url);
  if (path === "/api/position" && now[dev]?.podcast)
    return podcasts.position(now[dev]);
  if (path === "/api/position") return song && position(dev);
  if (path === "/api/spotify/player") return song && modes[dev];
  if (path === "/api/spotify/liked")
    return song && { available: true, liked: liked.has(song.uri) };
  if (path.startsWith("/api/spotify/"))
    return spotify(path, (url.searchParams.get("q") ?? "").trim());
  if (path === "/api/settings") {
    const d = devices.find((x) => x.id === dev);
    return {
      ...settings,
      ...choices[dev],
      name: d.name,
      model: d.model,
      ...(untested[dev] && { untested: true }),
      alarms: alarms[dev] ?? [],
      ...(d.model === "ST300" && { soundbar: SOUNDBAR }),
    };
  }
  if (path === "/api/version") {
    const v = {
      version: "0.1.0",
      os: "0.1.0",
      app: "0.1.0",
      api: 1,
      updatable: false,
      ...(pressEnded && { confirm: pressEnded }),
    };
    if (!offer) return v;
    return {
      ...v,
      updatable: true,
      updateMode: "firmware",
      ...(updating[dev] && { updateProgress: 42 }),
    };
  }
  if (path === "/api/releases") {
    const stable = offer
      ? { tag: "v0.2.0", name: "", notes: "", publishedAt: "" }
      : null;
    return {
      current: "0.1.0",
      updatable: offer,
      stable,
      core: { current: "0.1.0", latest: stable },
    };
  }
  // What is wrong (ADR 0157): nothing, but the update the demo offers.
  if (path === "/api/checks")
    return {
      checks: [
        ...(offer ? [{ id: "update", status: "warn", action: "update" }] : []),
        { id: "wifi", status: "ok" },
        { id: "storage", status: "ok" },
      ],
    };
  if (path === "/api/multiroom") return followers(dev);
  if (path === "/api/soundbar/tone") return dev === "tv" ? bar.tone : null;
  if (path === "/api/soundbar/lip-sync")
    return dev === "tv" ? { ms: bar.ms, max: 250 } : null;
  const choice = path.match(
    /^\/api\/soundbar\/(audio-mode|cec-mode|hdmi-input)$/,
  );
  if (choice) return dev === "tv" ? { mode: bar[choice[1]] } : null;
  if (path === "/api/bluetooth") {
    return {
      adapter: false,
      alias: "",
      powered: false,
      discoverable: false,
      devices: [],
    };
  }
  if (path === "/api/mqtt/status") return { connected: true, lastError: "" };
  if (path === "/api/upnp/servers") return [];
  if (path.startsWith("/api/tunein/")) {
    const q = (url.searchParams.get("query") ?? "").toLowerCase();
    const list = q
      ? STATIONS.filter((s) => (s.name + s.tagline).toLowerCase().includes(q))
      : STATIONS;
    return { body: list.map(station) };
  }
  return null;
}

// Who hears of a change on a speaker, as soundtapd's /api/events tells the page.
const watchers = new Set();
export function watch(fn) {
  watchers.add(fn);
  return () => watchers.delete(fn);
}
const push = (dev) => watchers.forEach((fn) => fn(dev));
// What that stream sends: the state now and on every change.
export const stateOf = (dev) => ({
  now: now[dev] ?? { source: "STANDBY" },
  volume: volumes[dev] ?? 0,
  muted: muted[dev] === true,
  presets: revision ? `demo-${revision}` : "demo",
});

// Puts something else on a speaker; what it played goes on its recently played list.
function put(dev, next) {
  const was = now[dev];
  if (was?.location && was.location !== next.location) {
    const entry = {
      source: was.podcast ? "PODCAST" : was.source,
      name: was.station,
      location: was.podcast ? `resume:${was.podcast.feed}` : was.location,
      art: was.logo,
      stoppedAt: new Date().toISOString(),
    };
    recent[dev] = [
      entry,
      ...(recent[dev] ?? []).filter((e) => e.location !== entry.location),
    ];
  }
  now[dev] = next;
  place[dev] = { at: 0, since: Date.now() };
  push(dev);
}
function playStation(dev, id, name = "") {
  const s = STATIONS.find((x) => x.tuneInId === id) ?? {
    ...STATIONS[0],
    tuneInId: id,
    name,
  };
  const track = TRACKS[Math.max(0, STATIONS.indexOf(s)) % TRACKS.length];
  put(dev, {
    source: "TUNEIN",
    station: s.name,
    stationId: s.tuneInId,
    location: `/v1/playback/station/${s.tuneInId}`,
    logo: logo(s),
    track: track.name,
    artist: track.artists[0].name,
    playStatus: "PLAY_STATE",
    art: track.artwork,
  });
}
// A Spotify song: one asked for by its URI, else the first of what was asked for.
function playSong(dev, uri, from = "Spotify", artwork = "") {
  const track = TRACKS.find((t) => t.uri === uri) ?? TRACKS[0];
  put(dev, {
    source: "SPOTIFY",
    station: from,
    location: uri,
    logo: artwork || track.artwork,
    uri: track.uri,
    track: track.name,
    artist: track.artists[0].name,
    album: track.album.name,
    durationMs: track.durationMs,
    playStatus: "PLAY_STATE",
    art: track.artwork,
    canSkip: true,
  });
}
function skip(dev, step) {
  const at = TRACKS.findIndex((t) => t.uri === now[dev]?.uri);
  if (at < 0) return;
  const next = TRACKS[(at + step + TRACKS.length) % TRACKS.length];
  now[dev] = {
    ...now[dev],
    uri: next.uri,
    track: next.name,
    artist: next.artists[0].name,
    album: next.album.name,
    durationMs: next.durationMs,
    art: next.artwork,
  };
  place[dev] = { at: 0, since: Date.now() };
  push(dev);
}
function pause(dev, on) {
  if (now[dev]?.source !== "SPOTIFY") return;
  place[dev] = {
    at: position(dev).positionMs,
    since: on ? null : Date.now(),
  };
  now[dev] = { ...now[dev], playStatus: on ? "PAUSE_STATE" : "PLAY_STATE" };
  push(dev);
}
function playPodcast(dev, sent) {
  const next = podcasts.playing(sent);
  if (next) put(dev, next);
}
// A transport key while a podcast plays.
function podcastKey(dev, key) {
  now[dev] = podcasts.key(now[dev], key);
  push(dev);
}
// What a preset or a scene plays, by its source.
function playItem(dev, { source, location, name, art }) {
  if (source === "SPOTIFY") playSong(dev, location, name, art);
  // The show after how it plays, as in new:https://...
  else if (source === "PODCAST")
    playPodcast(dev, { feed: location.replace(/^\w+?:/, "") });
  else playStation(dev, location, name);
}
function playPreset(dev, slot) {
  const p = presets[dev]?.find((x) => x.slot === slot);
  if (!p) return;
  if (p.source === "SCENE") startScene(p.location);
  else
    playItem(dev, { ...p, location: p.stationId || p.location, art: p.logo });
}

// The writes about what plays: true when `path` was one.
function playback(path, dev, sent) {
  const slot = path.match(/^\/api\/play\/(\d)$/);
  if (slot) playPreset(dev, Number(slot[1]));
  else if (path === "/api/play") playStation(dev, sent.stationId, sent.name);
  else if (path === "/api/stop" || (path === "/api/power" && !sent.on))
    put(dev, { source: "STANDBY" });
  else if (path === "/api/spotify/play")
    playSong(
      dev,
      sent.uri ?? sent.context,
      sent.item?.name,
      sent.item?.artwork,
    );
  else if (path === "/api/spotify/pause") pause(dev, true);
  else if (path === "/api/spotify/resume") pause(dev, false);
  else if (path === "/api/spotify/next") skip(dev, 1);
  else if (path === "/api/spotify/previous") skip(dev, -1);
  else if (path === "/api/spotify/shuffle") modes[dev].shuffle = sent.on;
  else if (path === "/api/spotify/repeat") modes[dev].repeat = sent.mode;
  else if (path === "/api/spotify/liked")
    liked[sent.on ? "add" : "delete"](now[dev]?.uri);
  else if (path === "/api/podcasts/play") playPodcast(dev, sent);
  else if (path === "/api/key" && now[dev]?.podcast) podcastKey(dev, sent.key);
  else if (path === "/api/seek" && now[dev]?.podcast)
    podcasts.seek(now[dev], sent.positionMs);
  else if (path === "/api/seek" && now[dev]?.source === "SPOTIFY") {
    const running = now[dev].playStatus === "PLAY_STATE";
    place[dev] = { at: sent.positionMs, since: running ? Date.now() : null };
  } else return false;
  return true;
}

// The writes about what a speaker keeps: true when `path` was one.
function kept(method, path, dev, sent) {
  const slot = path.match(/^\/api\/presets\/(\d)$/);
  const list =
    path === "/api/favorites"
      ? favorites
      : path === "/api/recent"
        ? recent
        : null;
  if (slot) {
    const n = Number(slot[1]);
    presets[dev] = presets[dev].filter((p) => p.slot !== n);
    if (method === "PUT")
      presets[dev].push({
        slot: n,
        source: sent.source ?? "TUNEIN",
        name: sent.name ?? "",
        stationId: sent.stationId ?? "",
        location: sent.location ?? "",
        // A scene on a preset shows the picture of what it plays.
        logo:
          (sent.source === "SCENE"
            ? scenes.find((s) => s.id === sent.location)?.item.art
            : sent.logo) ?? "",
      });
    presets[dev].sort((a, b) => a.slot - b.slot);
    revision += 1;
    push(dev);
  } else if (list) {
    list[dev] = list[dev].filter((e) => e.location !== sent.location);
    if (method === "POST") list[dev].unshift(sent);
  } else return false;
  return true;
}

// A subset of the settings, as PUT /api/settings takes it: a group of them keeps the rest.
function change(dev, sent) {
  const mine = { ...choices[dev] };
  for (const [key, value] of Object.entries(sent)) {
    if (key === "name" || !(key in settings)) continue;
    mine[key] =
      typeof value === "object" && value !== null
        ? { ...settings[key], ...mine[key], ...value }
        : value;
  }
  if (mine.mqtt?.password) {
    delete mine.mqtt.password;
    mine.mqtt.hasPassword = true;
  }
  choices[dev] = mine;
}

const speakerAt = (host) =>
  devices.find((d) => d.ip === host || `${d.id}.local` === host);

// Every write: what the page asked for happens, and the rest is accepted and forgotten.
async function write(method, path, dev, sent) {
  if (path.startsWith("/api/trial")) return answerTrial(path, dev, sent);
  if (path === `/api/stock/${STOCK.deviceID}`) return installStock(sent);
  if (playback(path, dev, sent)) return { status: "ok" };
  if (kept(method, path, dev, sent)) return {};
  if (path === "/api/podcasts") podcasts.follow(method, sent);
  const alarm = path.match(/^\/api\/alarms(?:\/([^/]+))?$/);
  if (alarm) return setAlarm(dev, alarm[1], method, sent);
  const scene = path.match(/^\/api\/scenes(?:\/([^/]+?)(\/start)?)?$/);
  if (scene?.[2]) return startScene(scene[1]);
  if (scene) return setScene(scene[1], method, sent);
  if (path === "/api/wifi/scan") return { networks: SURVEY };
  if (path === "/api/wifi")
    joined = { ssid: sent.ssid, security: sent.security };
  const other = path.match(
    /^\/api\/multiroom\/clients\/([^/]+)(?:\/(volume|membership))?$/,
  );
  if (other)
    return setOther(dev, decodeURIComponent(other[1]), other[2], method, sent);
  if (path === "/api/multiroom/invite") {
    const d = speakerAt(sent.ip);
    if (d) leaders[d.id] = dev;
  }
  if (path === "/api/multiroom/follow") {
    const leader = speakerAt(sent.host);
    if (leader) leaders[dev] = leader.id;
    else if (!sent.host) delete leaders[dev];
  }
  if (path === "/api/channel") channels[dev] = sent.channel;
  if (path === "/api/volume" && typeof sent.volume === "number") {
    volumes[dev] = Math.max(0, Math.min(100, Math.round(sent.volume)));
    delete muted[dev]; // setting a level is asking to hear it
    push(dev);
  }
  if (path === "/api/mute" && typeof sent.muted === "boolean") {
    muted[dev] = sent.muted;
    push(dev);
    return { volume: volumes[dev] ?? 0, muted: sent.muted };
  }
  if (path === "/api/sleep") {
    const minutes = sent.minutes ?? 0;
    sleep[dev] = {
      minutes,
      endsAt: minutes
        ? new Date(Date.now() + minutes * 60000).toISOString()
        : "",
    };
    return sleep[dev];
  }
  if (path === "/api/settings") {
    const d = devices.find((x) => x.id === dev);
    if (d && typeof sent.name === "string") d.name = sent.name;
    change(dev, sent);
  }
  if (path === "/api/soundbar/tone")
    for (const [key, value] of Object.entries(sent))
      if (bar.tone[key])
        bar.tone = { ...bar.tone, [key]: { ...bar.tone[key], value } };
  if (path === "/api/soundbar/lip-sync") bar.ms = sent.ms;
  const choice = path.match(
    /^\/api\/soundbar\/(audio-mode|cec-mode|hdmi-input)$/,
  );
  if (choice) bar[choice[1]] = sent.mode;
  return {};
}

// Which speaker a path is for, and the path there. Both forms the real proxy takes reach a
// speaker by its id: /api/devices/<id>/now and /api/devices/<id>/api/now.
export function route(path) {
  const m = path.match(/^\/api\/devices\/([^/]+)(\/.+)$/);
  return m
    ? {
        dev: decodeURIComponent(m[1]),
        path: m[2].replace(/^(?!\/api\/)/, "/api"),
      }
    : { dev: devices.find((d) => d.self).id, path };
}

// What Apple's podcast search answers, for the page that must not ask Apple.
export const searchPodcasts = (term) => podcasts.search(term);

// One call to the API: the status and the JSON it answers, or null for one that never answers.
// `sent` is the body of a write.
export async function answer(method, url, sent = {}) {
  const { dev, path } = route(url.pathname);
  const update = /^\/api\/(core-)?update$/.test(path) && method === "POST";
  // An untested model stays on its first start until its owner answered.
  if (update && trials[dev])
    return {
      status: 409,
      body: {
        error: "this start is not confirmed yet",
        code: "boot_unconfirmed",
      },
    };
  // Keep the Core download in progress so the page can follow it.
  if (update && offer) {
    updating[dev] = true;
    return null;
  }
  if (method !== "GET") {
    const { failed = 200, ...body } = await write(method, path, dev, sent);
    return { status: failed, body };
  }
  const body = api(path, dev, url);
  return body === null
    ? { status: 404, body: { error: "not_found" } }
    : { status: body.failed ?? 200, body };
}

// The drawing at /<kind>/<name>.svg, or null; and every one there is.
export function drawing(kind, name) {
  if (kind === "logo") {
    const s = STATIONS.find((x) => x.tuneInId === name);
    return s ? logoSvg(s) : null;
  }
  const seed = kind === "cover" ? covers.get(name) : undefined;
  return seed === undefined ? null : artSvgFor(seed);
}
export const drawings = () => [
  ...STATIONS.map((s) => ["logo", s.tuneInId]),
  ...[...covers.keys()].map((name) => ["cover", name]),
];
