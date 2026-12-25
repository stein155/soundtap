// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The podcasts of the fake speakers (demo-speaker.mjs): shows to follow, their episodes and how
// far each is. Every speaker holds the same, as the real ones copy them to each other.
const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;
// The day the visual tests set the page's clock to (app/frontend/e2e/visual.spec.mjs).
const TODAY = Date.parse("2026-12-09T05:00:00Z");

const feedOf = (name) =>
  `https://podcasts.example/${name.toLowerCase().replace(/\W+/g, "-")}`;

const EPISODES = {
  "The Morning": [
    ["A cold start", 0, 22],
    ["The last ferry", 1, 21],
    ["Who owns the night train", 2, 24],
    [
      "A village without a baker, and the neighbours who now bake for the whole street before work",
      5,
      19,
    ],
  ],
  "Source Code": [
    ["Episode 48: keeping old speakers alive", 1, 46],
    ["Episode 47: a radio in fifty lines", 8, 41],
  ],
  "Night Shift": [
    ["The lighthouse", 3, 58],
    ["Two hours past midnight", 10, 61],
  ],
};

// The demo's podcasts, with their artwork from `coverOf`.
export function demoPodcasts(coverOf) {
  const catalogue = Object.entries(EPISODES).map(([name, list]) => ({
    feed: feedOf(name),
    name,
    art: coverOf(name),
    episodes: list.map(([title, days, minutes], i) => ({
      id: `${feedOf(name)}/${i}`,
      title,
      url: `${feedOf(name)}/${i}.mp3`,
      published: TODAY - days * DAY,
      durationMs: minutes * MINUTE,
    })),
  }));
  const [morning, source] = catalogue;
  const progress = (show, i, over) => ({
    feed: show.feed,
    id: show.episodes[i].id,
    updated: TODAY - i,
    ...over,
  });
  let shows = catalogue.map(({ feed, name, art }) => ({
    feed,
    name,
    art,
    updated: TODAY,
  }));
  const heard = [
    progress(source, 0, {
      title: source.episodes[0].title,
      show: source.name,
      art: source.art,
      url: source.episodes[0].url,
      positionMs: 28 * MINUTE,
      durationMs: 46 * MINUTE,
    }),
    progress(morning, 1, { done: true }),
  ];
  const find = (feed) => catalogue.find((show) => show.feed === feed);
  // Where each episode is, for the transport keys to move. It stands still by itself, so a
  // picture of it is the same every time.
  const places = new Map();
  const placeOf = (id) =>
    places.get(id) ?? heard.find((p) => p.id === id)?.positionMs ?? 0;
  return {
    // A GET: the answer, null for a 404.
    get(path, url) {
      if (path === "/api/podcasts") return { shows, progress: heard };
      if (path === "/api/podcasts/new")
        return shows
          .map(({ feed }) => find(feed))
          .map(({ feed, name, art, episodes }) => ({
            feed,
            show: name,
            art,
            episode: episodes[0],
          }));
      if (path === "/api/podcasts/episodes")
        return find(url.searchParams.get("feed")) ?? null;
      return null;
    },
    // What Apple's search answers for a term, in its own words.
    search(term) {
      const asked = term.trim().toLowerCase();
      const results = catalogue
        .filter((show) => show.name.toLowerCase().includes(asked))
        .map(({ feed, name, art }) => ({
          feedUrl: feed,
          collectionName: name,
          artistName: "Harbour Radio",
          artworkUrl600: art,
        }));
      return { results };
    },
    // Follows a show, or stops following it.
    follow(method, { feed, name, art }) {
      shows = shows.filter((show) => show.feed !== feed);
      if (method === "POST") shows.push({ feed, name, art, updated: TODAY });
    },
    // What a speaker says it plays once an episode is asked for: that one, or the first.
    playing({ feed, episode }) {
      const show = find(feed);
      if (!show) return null;
      const { id, title, url } =
        show.episodes.find((e) => e.id === episode) ?? show.episodes[0];
      return {
        source: "UPNP",
        station: show.name,
        track: title,
        artist: show.name,
        playStatus: "PLAY_STATE",
        art: show.art,
        logo: show.art,
        // The speaker's software names the file it reads there.
        stationId: url,
        location: url,
        podcast: { feed, episode: id },
      };
    },
    // A transport key while a speaker plays an episode: what it plays from then on.
    key(now, key) {
      const id = now.podcast.episode;
      const step = { NEXT_TRACK: 30_000, PREV_TRACK: -15_000 }[key];
      const end = this.position(now)?.durationMs ?? 0;
      if (step)
        places.set(id, Math.max(0, Math.min(end - 2000, placeOf(id) + step)));
      const playStatus = { PLAY: "PLAY_STATE", PAUSE: "PAUSE_STATE" }[key];
      return playStatus ? { ...now, playStatus } : now;
    },
    seek({ podcast }, positionMs) {
      places.set(podcast.episode, positionMs);
    },
    // Where the episode a speaker plays is.
    position({ podcast }) {
      const episode = find(podcast.feed)?.episodes.find(
        (e) => e.id === podcast.episode,
      );
      const at = placeOf(podcast.episode);
      return episode
        ? { positionMs: at, durationMs: episode.durationMs, seekable: true }
        : null;
    },
  };
}
