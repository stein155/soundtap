// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Drives the Android app on a running emulator, for .github/workflows/android-tv.yml: a TV
// with the remote's keys, or a tablet turned both ways. The app is built against the demo
// speaker on the host (10.0.2.2:8080). Writes screenshots and a log of where the focus went
// to the output directory.
//   node android-check.mjs <tv|tablet> <out-dir> <apk>
import { spawnSync } from "node:child_process";
import { appendFileSync, mkdirSync, writeFileSync } from "node:fs";

const [kind, out, apk] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const adb = (...args) =>
  spawnSync("adb", args, { encoding: "utf8", maxBuffer: 64 << 20 });
const sh = (...args) => adb("shell", ...args).stdout.trim();
const sleep = (s) => new Promise((r) => setTimeout(r, s * 1000));
const log = (text) => {
  console.log(text);
  appendFileSync(`${out}/log.txt`, `${text}\n`);
};
const shot = (name) => {
  const r = spawnSync("adb", ["exec-out", "screencap", "-p"], {
    maxBuffer: 64 << 20,
  });
  writeFileSync(`${out}/${name}.png`, r.stdout);
};
const key = async (code, wait = 1) => {
  sh("input", "keyevent", code);
  await sleep(wait);
};

// The focused node of the screen as the accessibility tree shows it.
const focused = () => {
  sh("uiautomator", "dump", "/sdcard/ui.xml");
  const xml = adb("exec-out", "cat", "/sdcard/ui.xml").stdout;
  for (const node of xml.match(/<node [^>]*>/g) ?? []) {
    if (!node.includes('focused="true"')) continue;
    const get = (k) => new RegExp(`${k}="([^"]*)"`).exec(node)?.[1] ?? "";
    const name = get("content-desc") || get("text");
    return `${get("class").split(".").pop()} | ${name} | ${get("bounds")}`;
  }
  return "(nothing focused)";
};

// The bounds of the view that has the focus, in the window on top (a layer's too, which
// uiautomator does not see).
const layerFocus = () => {
  const top = adb("shell", "dumpsys activity top").stdout;
  const app = top.slice(top.lastIndexOf("[MainActivity]"));
  const lines = app.split("\n").filter((l) => /\s\.F\.{6}\s/.test(l));
  return /(\d+,\d+-\d+,\d+)/.exec(lines.at(-1) ?? "")?.[1] ?? "";
};

const installed = adb("install", "-r", apk);
if (installed.status !== 0) {
  log(`install failed: ${installed.stdout}${installed.stderr}`);
  process.exit(1);
}
log(
  `== ${kind}: ${sh("getprop", "ro.product.model")}, ${sh("wm", "density")}, ${sh("wm", "size")}`,
);
const leanback = adb(
  "shell",
  "cmd package query-activities --brief -a android.intent.action.MAIN -c android.intent.category.LEANBACK_LAUNCHER",
).stdout;
log(`leanback launcher lists the app: ${leanback.includes("app.soundtap")}`);
const features = sh("pm", "list", "features");
log(
  `device features: leanback=${features.includes("android.software.leanback")}`,
);
sh("pm", "grant", "app.soundtap", "android.permission.ACCESS_LOCAL_NETWORK");
sh(
  "am",
  "start",
  "-W",
  "-a",
  "android.intent.action.MAIN",
  "-c",
  `android.intent.category.${kind === "tv" ? "LEANBACK_LAUNCHER" : "LAUNCHER"}`,
  "-n",
  "app.soundtap/.MainActivity",
);
await sleep(15);
shot("00-start");
log(
  `window: ${adb("shell", "dumpsys window | grep -m1 -o 'mCurrentFocus=.*'").stdout.trim()}`,
);
log(
  `the app's screen: ${adb("shell", "dumpsys activity activities | grep -i -m6 -E 'sw[0-9]+dp|orientation|screenLayout'").stdout.trim()}`,
);

if (kind === "tv") {
  // Every control reachable, and visibly focused, with the D-pad.
  await key("KEYCODE_DPAD_DOWN", 2);
  for (let i = 1; i <= 14; i++) {
    log(`down ${i}: ${focused()}`);
    shot(`down-${String(i).padStart(2, "0")}`);
    await key("KEYCODE_DPAD_DOWN");
  }
  for (let i = 1; i <= 4; i++) {
    await key("KEYCODE_DPAD_RIGHT");
    log(`right ${i}: ${focused()}`);
  }
  shot("right");
  // A layer takes the remote's focus: the speaker bar opens the speakers, and the focus
  // must land on one of them, not on the dim over the whole screen (which held it once).
  for (let i = 0; i < 10; i++) await key("KEYCODE_DPAD_DOWN", 0.6);
  await key("KEYCODE_DPAD_LEFT");
  await key("KEYCODE_DPAD_CENTER", 3);
  shot("speakers");
  const held = layerFocus();
  log(`speakers sheet focus: ${held}`);
  if (held === "" || held.startsWith("0,0-")) {
    log("FAIL: the speakers sheet has no focus of its own");
    process.exitCode = 1;
  }
  await key("KEYCODE_BACK", 2);
  // Enter opens something, back closes it.
  await key("KEYCODE_DPAD_CENTER", 3);
  shot("enter");
  log(`after enter: ${focused()}`);
  await key("KEYCODE_BACK", 2);
  shot("back");
  log(`after back: ${focused()}`);
  // Real TVs report 213 dpi at 1080p, not the 320 of this image.
  sh("wm", "density", "213");
  await sleep(10);
  shot("dpi213");
  log(`at 213 dpi: ${focused()}`);
} else {
  sh("settings", "put", "system", "accelerometer_rotation", "0");
  for (const rot of [0, 1, 2, 3]) {
    sh("settings", "put", "system", "user_rotation", String(rot));
    await sleep(4);
    shot(`rot${rot}-home`);
    sh("input", "tap", "500", "700"); // a tile or a row, wherever it falls
    await sleep(3);
    shot(`rot${rot}-next`);
  }
}
log("== done");
