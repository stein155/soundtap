// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Serves the built SoundTap web UI with the demo speakers (demo-speaker.mjs) behind /api, for
// the README screenshots (shoot.mjs) and the end-to-end tests (app/frontend/e2e). No
// dependencies.
// Usage: node demo-server.mjs <dist-dir> [port] [host]
// It listens on 127.0.0.1 only, where its callers reach it (they run beside it, in the same
// container or on the same machine); give a host (0.0.0.0, say) to serve other machines too.
//
// The speakers keep a little state, so a test can watch the page act on it: the volume a
// slider set, the name and Wi-Fi a setup sent, and a live /api/events stream as the real
// speaker pushes it. /api/demo/* is the tests' remote control, not part of SoundTap's API:
//   POST /api/demo/away   the speaker goes away: every /api call fails, streams drop
//   POST /api/demo/back   it answers again
//   POST /api/demo/reset  back to the state it started in
//   POST /api/demo/offer-update  every speaker offers SoundTap 0.2.0; one asked to update then
//                         downloads it for ever, 42% of the way (an update the page follows)
//   POST /api/demo/trial  Keuken becomes a model SoundTap was not tested on, just installed: it
//                         asks whether sound and network work (/api/trial)
//   POST /api/demo/no-press  nobody holds a key on the speaker: going back and an install
//                         upload are refused
//   POST /api/demo/serve/<id>   that speaker answers to soundtap.local from now on
//   POST /api/demo/unplug/<id>  that speaker is unplugged, or back
//   POST /api/demo/others  a phone with the Snapcast app plays along with Woonkamer, and a
//                         computer that ran snapclient left a while ago
//   GET  /api/demo/state  what the page has sent: volumes, names, the Wi-Fi it joined,
//                         the speakers asked to update, the test sounds, the trials still open
//                         and the installs it asked for
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { extname, join, normalize } from "node:path";
import {
  addOthers,
  answer,
  askPress,
  drawing,
  noPress,
  offerUpdate,
  onTrial,
  reset,
  route,
  sentSoFar,
  serveFrom,
  stateOf,
  unplug,
  watch,
} from "./demo-speaker.mjs";

const [dist, port = "8080", host = "127.0.0.1"] = process.argv.slice(2);
const TYPES = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".css": "text/css",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".woff2": "font/woff2",
  ".webmanifest": "application/json",
};
let away = false;

// The live stream of each speaker, as soundtapd sends it: a state push now and on every
// change, and a ping every few seconds so the page can tell a stream that died.
const streams = new Set();
const event = (name, data) =>
  `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`;
watch((dev) => {
  for (const s of streams)
    if (s.dev === dev) s.res.write(event("state", stateOf(dev)));
});
function stream(req, res, dev) {
  res.writeHead(200, {
    "content-type": "text/event-stream",
    "cache-control": "no-cache",
  });
  res.write("retry: 1000\n\n");
  res.write(event("state", stateOf(dev)));
  const s = {
    res,
    dev,
    ping: setInterval(() => res.write(event("ping", {})), 5000),
  };
  streams.add(s);
  req.on("close", () => {
    clearInterval(s.ping);
    streams.delete(s);
  });
}
function dropStreams() {
  for (const s of streams) {
    clearInterval(s.ping);
    s.res.end();
  }
  streams.clear();
}

const body = (req) =>
  new Promise((resolve) => {
    let text = "";
    req.on("data", (chunk) => (text += chunk));
    req.on("end", () => {
      try {
        resolve(JSON.parse(text || "{}"));
      } catch {
        resolve({});
      }
    });
  });

// An update file (POST /api/firmware). A check reads it and finds it fits. An install waits for
// a key held on the speaker; without one it is refused as soundtapd refuses it, before the file
// is read, and the connection closes with the rest of the file still coming.
const REPORT = {
  size: 0,
  modules: [],
  kernel: "mainline",
  models: ["SoundTouch 10"],
  installable: true,
  confirm: "install",
};
function firmware(req, res, install) {
  const json = (code, body, headers = {}) => {
    res.writeHead(code, { "content-type": "application/json", ...headers });
    res.end(JSON.stringify(body));
  };
  const read = (report) => {
    req.on("end", () => json(200, report));
    req.resume();
  };
  if (!install) return read(REPORT);
  setTimeout(() => {
    if (askPress()) return read({ ...REPORT, installed: true });
    json(
      403,
      {
        error: "hold a button on the speaker to confirm",
        code: "not_confirmed",
      },
      { connection: "close" },
    );
    // Go's server waits half a second after its answer, then closes.
    setTimeout(() => req.socket.destroy(), 500);
  }, 1500);
}

function demo(path, res) {
  if (path === "/api/demo/away") {
    away = true;
    dropStreams();
  } else if (path === "/api/demo/back") away = false;
  else if (path === "/api/demo/offer-update") offerUpdate();
  else if (path === "/api/demo/others") addOthers();
  else if (path === "/api/demo/trial") onTrial("keuken");
  else if (path === "/api/demo/no-press") noPress();
  else if (path.startsWith("/api/demo/serve/")) {
    serveFrom(path.slice("/api/demo/serve/".length));
    dropStreams();
  } else if (path.startsWith("/api/demo/unplug/"))
    unplug(path.slice("/api/demo/unplug/".length));
  else if (path === "/api/demo/reset") {
    dropStreams();
    away = false;
    reset();
  } else if (path !== "/api/demo/state") return false;
  res.writeHead(200, { "content-type": "application/json" });
  res.end(JSON.stringify({ away, ...sentSoFar() }));
  return true;
}

createServer(async (req, res) => {
  const url = new URL(req.url, "http://x");
  const path = url.pathname;
  const send = (code, type, body) => {
    res.writeHead(code, { "content-type": type });
    res.end(body);
  };
  if (path.startsWith("/api/") || path.includes("/api/")) {
    const art = path.match(/\/api\/demo\/(logo|cover)\/([\w-]+)\.svg$/);
    const svg = art && drawing(art[1], art[2]);
    if (svg) return send(200, "image/svg+xml", svg);
    if (path.startsWith("/api/demo/") && demo(path, res)) return;
    if (away) return send(503, "text/plain", "away");
    if (path.endsWith("/api/firmware") && req.method === "POST")
      return firmware(req, res, url.searchParams.get("install") === "1");
    const to = route(path);
    if (to.path === "/api/events") return stream(req, res, to.dev);
    if (path.includes("/events")) return send(404, "text/plain", "no stream");
    const said = await answer(
      req.method,
      url,
      req.method === "GET" ? {} : await body(req),
    );
    if (said === null) return; // left open: the page waits
    return send(said.status, "application/json", JSON.stringify(said.body));
  }
  try {
    const file = join(dist, normalize(path === "/" ? "/index.html" : path));
    send(
      200,
      TYPES[extname(file)] ?? "application/octet-stream",
      await readFile(file),
    );
  } catch {
    send(404, "text/plain", "not found");
  }
}).listen(Number(port), host);
