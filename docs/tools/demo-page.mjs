// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The website's demo (/demo/): the web UI on speakers that exist only in the page. Loaded
// before the app, it answers the app's calls to /api from demo-speaker.mjs, so nothing is asked
// of a server and nothing the visitor does leaves the page. build-demo.mjs puts it there.
//   ?lang=nl            the UI's language, as the page that links here has it
//   ?rooms=A,B,C,D      the speakers' names
import {
  answer,
  nameRooms,
  route,
  searchPodcasts,
  stateOf,
  watch,
} from "./demo-speaker.mjs";

const params = new URLSearchParams(location.search);
const rooms = (params.get("rooms") ?? "").split(",").filter(Boolean);
nameRooms(rooms.length ? rooms : ["Living room", "Kitchen", "Bedroom", "TV"]);

// The app's own preferences (app/frontend/src/lib/storage.ts): every visit starts on the first
// speaker, in the language asked for.
try {
  localStorage.setItem("soundtap.device", "woonkamer");
  localStorage.removeItem("soundtap.rooms");
  if (params.has("lang"))
    localStorage.setItem("soundtap-lang", params.get("lang"));
} catch {
  /* No storage: the app then starts afresh by itself. */
}

// Inside the landing page's phone, the app keeps clear of its camera and round corners, and
// scrolling past the end of a list scrolls the page on.
if (window.parent !== window) {
  const style = document.createElement("style");
  style.textContent =
    "html,body{overscroll-behavior:auto!important}" +
    ":root{--phone-inset-top:44px;--phone-inset-bottom:28px}";
  document.head.append(style);
}

// The address of an API call, or null for anything else.
function apiAddress(input) {
  const url = new URL(input instanceof Request ? input.url : input, location);
  return url.origin === location.origin && url.pathname.startsWith("/api/")
    ? url
    : null;
}

// A page a speaker serves itself (the API reference, /api/docs) is not on the website: its
// link goes to the site's page about the API instead. Before the press ends, so a middle
// click and the link's menu get that address too.
function offSpeaker(event) {
  const link = event.target.closest?.("a[href]");
  if (link && apiAddress(link.href))
    link.href = new URL("../owners/api-stability/", location).href;
}
document.addEventListener("pointerdown", offSpeaker, true);
document.addEventListener("click", offSpeaker, true);

const LATENCY_MS = 60; // a speaker on the same Wi-Fi
const realFetch = window.fetch.bind(window);
// The search for podcasts, which the app asks of Apple: the demo looks among its own.
function podcastTerm(input) {
  const url = new URL(input instanceof Request ? input.url : input, location);
  return url.hostname === "itunes.apple.com"
    ? (url.searchParams.get("term") ?? "")
    : null;
}
window.fetch = (input, init = {}) => {
  const term = podcastTerm(input);
  if (term !== null)
    return Promise.resolve(Response.json(searchPodcasts(term)));
  const url = apiAddress(input);
  if (!url) return realFetch(input, init);
  return new Promise((resolve, reject) => {
    const { signal } = init;
    const stop = () => reject(signal.reason);
    if (signal?.aborted) return stop();
    signal?.addEventListener("abort", stop, { once: true });
    setTimeout(async () => {
      if (signal?.aborted) return;
      let sent = {};
      try {
        sent = JSON.parse(init.body ?? "{}");
      } catch {
        /* Not JSON: nothing the speakers read. */
      }
      const said = await answer(
        (init.method ?? "GET").toUpperCase(),
        url,
        sent,
      );
      if (said) resolve(Response.json(said.body, { status: said.status }));
    }, LATENCY_MS);
  });
};

// A file for the speaker (its firmware) goes nowhere: the upload fails at once.
const { open, send } = XMLHttpRequest.prototype;
XMLHttpRequest.prototype.open = function (method, url, ...rest) {
  this.toSpeaker = apiAddress(url) !== null;
  return open.call(this, method, url, ...rest);
};
XMLHttpRequest.prototype.send = function (body) {
  if (!this.toSpeaker) return send.call(this, body);
  setTimeout(() => this.dispatchEvent(new ProgressEvent("error")), LATENCY_MS);
};

// The live stream of a speaker, as /api/events sends it.
const PING_MS = 5000;
class DemoStream extends EventTarget {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;

  constructor(address) {
    super();
    this.readyState = DemoStream.CONNECTING;
    const { dev, path } = route(new URL(address, location).pathname);
    const say = (name, data) =>
      this.dispatchEvent(
        new MessageEvent(name, { data: JSON.stringify(data) }),
      );
    setTimeout(() => {
      if (this.readyState === DemoStream.CLOSED) return;
      if (path !== "/api/events") {
        this.readyState = DemoStream.CLOSED;
        this.onerror?.(new Event("error"));
        return;
      }
      this.readyState = DemoStream.OPEN;
      this.onopen?.(new Event("open"));
      say("state", stateOf(dev));
      this.ping = setInterval(() => say("ping", {}), PING_MS);
      this.unwatch = watch((id) => {
        if (id === dev) say("state", stateOf(dev));
      });
    }, LATENCY_MS);
  }

  close() {
    this.readyState = DemoStream.CLOSED;
    clearInterval(this.ping);
    this.unwatch?.();
  }
}
window.EventSource = DemoStream;
