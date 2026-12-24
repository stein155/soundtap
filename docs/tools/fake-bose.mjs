// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A speaker that still runs Bose's software, as far as the app's install wizard asks it (port
// 8090 on a real speaker): /info, /clockTime, /swUpdateStart and /swUpdateQuery. For the store
// screenshots of the wizard on an emulator, which finds it on its own /24 (10.0.2.2, the
// machine running this). No dependencies.
// Usage: node fake-bose.mjs [port] [host]
//
// Asked to install, it stays at the step /demo/hold last named (downloading 42% at first), so
// a screenshot can be taken there; /demo/finish completes the install, after which the app
// looks for SoundTap on the speaker's web port (the demo server, run beside this).
//   POST /demo/hold?state=installing&percent=64   the step the install shows
//   POST /demo/finish                             the install completes
//   POST /demo/reset                              back to Bose, no install asked
//   POST /demo/name?name=Living%20room            the name /info gives
import { createServer } from "node:http";

const [port = "18090", host = "127.0.0.1"] = process.argv.slice(2);

const start = {
  name: "Woonkamer",
  started: false,
  state: "downloading",
  percent: 42,
};
let speaker = { ...start };

const xml = (res, body) => {
  res.writeHead(200, { "Content-Type": "text/xml" });
  res.end(`<?xml version="1.0" encoding="UTF-8" ?>${body}`);
};

createServer((req, res) => {
  const url = new URL(req.url ?? "/", "http://x");
  const q = url.searchParams;
  switch (url.pathname) {
    case "/info":
      return xml(
        res,
        `<info deviceID="A0F6FD000001"><name>${speaker.name}</name><type>SoundTouch 20</type>` +
          `<margeAccountUUID></margeAccountUUID></info>`,
      );
    case "/clockTime":
      return xml(
        res,
        `<clockTime utcTime="${Math.floor(Date.now() / 1000)}" />`,
      );
    case "/swUpdateStart":
      speaker.started = true;
      return xml(res, "<status>/swUpdateStart</status>");
    case "/swUpdateQuery": {
      const state = speaker.started ? speaker.state : "idle";
      const percent = speaker.started ? speaker.percent : 0;
      return xml(
        res,
        `<swUpdateQuery><state>${state}</state><percentComplete>${percent}</percentComplete></swUpdateQuery>`,
      );
    }
    case "/demo/hold":
      speaker.state = q.get("state") ?? speaker.state;
      speaker.percent = Number(q.get("percent") ?? speaker.percent);
      break;
    case "/demo/finish":
      speaker.state = "completed";
      speaker.percent = 100;
      break;
    case "/demo/reset":
      speaker = { ...start, name: speaker.name };
      break;
    case "/demo/name":
      speaker.name = q.get("name") ?? speaker.name;
      break;
    default:
      res.writeHead(404);
      return res.end();
  }
  res.writeHead(204);
  res.end();
}).listen(Number(port), host);
