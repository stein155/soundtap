// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Makes the Google Play art for TVs and tablets: the TV banner (the one the app's manifest
// names, and the one the listing takes), and screenshots of the demo UI in every language,
// at the sizes Play asks for. The app draws the same UI on every screen, so these are the
// web build's pages at the size the app is laid out at there (a TV at 960 x 540 dp, twice
// over; a 7-inch tablet at 600 x 960 dp and a 10-inch at 800 x 1280, twice over), photographed
// with a fake speaker as the README's are (shoot.mjs).
//
// Run inside the Playwright image, as in-container.sh runs it (it starts the demo speaker on
// :8080), with /app (app/frontend, writable), /fonts (the app's @expo-google-fonts/montserrat)
// and /messages (app/frontend/src/lib/i18n/messages) mounted:
//   docker run --env PLAYWRIGHT_VERSION=<the image's> ... sh /tools/in-container.sh compose-tv.mjs
// Writes /app/assets/tv-banner.png (640 x 360, 320 x 180 dp at xhdpi), and per Play locale in
// /app/fastlane/metadata/android: images/tvBanner.png (1280 x 720, en-US only: it carries no
// language), images/tvScreenshots (1920 x 1080), images/sevenInchScreenshots (1200 x 1920) and
// images/tenInchScreenshots (1600 x 2560), numbered from 1 (JPEG: 25 languages of PNGs would weigh the repository down by a hundred megabytes).
import { chromium } from "playwright";
import { mkdirSync, readFileSync, rmSync } from "node:fs";

// The app's languages as Play names its listings, and as the browser names them.
const LANGS = {
  af: ["af", "af-ZA"],
  cs: ["cs-CZ", "cs-CZ"],
  da: ["da-DK", "da-DK"],
  de: ["de-DE", "de-DE"],
  el: ["el-GR", "el-GR"],
  en: ["en-US", "en-US"],
  es: ["es-ES", "es-ES"],
  fi: ["fi-FI", "fi-FI"],
  fr: ["fr-FR", "fr-FR"],
  hu: ["hu-HU", "hu-HU"],
  it: ["it-IT", "it-IT"],
  ja: ["ja-JP", "ja-JP"],
  ko: ["ko-KR", "ko-KR"],
  nb: ["no-NO", "nb-NO"],
  nl: ["nl-NL", "nl-NL"],
  pl: ["pl-PL", "pl-PL"],
  pt: ["pt-BR", "pt-BR"],
  ro: ["ro", "ro-RO"],
  ru: ["ru-RU", "ru-RU"],
  sl: ["sl", "sl-SI"],
  sv: ["sv-SE", "sv-SE"],
  th: ["th", "th-TH"],
  tr: ["tr-TR", "tr-TR"],
  "zh-hans": ["zh-CN", "zh-CN"],
  "zh-hant": ["zh-TW", "zh-TW"],
};

// Where each kind of screenshot is shot: the app's size in dp and the pixel ratio.
const KINDS = {
  tvScreenshots: { width: 960, height: 540, scale: 2 },
  sevenInchScreenshots: { width: 600, height: 960, scale: 2 },
  tenInchScreenshots: { width: 800, height: 1280, scale: 2 },
};

const face = (weight, file) =>
  `@font-face{font-family:Montserrat;font-weight:${weight};src:url(data:font/ttf;base64,${readFileSync(`/fonts/${file}`).toString("base64")})}`;
const fonts = face(800, "800ExtraBold/Montserrat_800ExtraBold.ttf");

// Stockholm's look (ADR 0142): black, white, the mark and the name in heavy capitals.
const bannerHtml = `<!doctype html><style>${fonts}
*{margin:0;box-sizing:border-box}
body{width:1280px;height:720px;background:#111;color:#f5f5f7;display:flex;align-items:center;
  justify-content:center;gap:48px;font-family:Montserrat,sans-serif;-webkit-font-smoothing:antialiased}
span{font-weight:800;font-size:132px;letter-spacing:-.02em;text-transform:uppercase}
</style><svg width="240" height="254" viewBox="60 40 162 172" aria-hidden="true"><g fill="none" stroke="#f5f5f7" stroke-width="16" stroke-linecap="round"><circle cx="96" cy="176" r="28"/><path d="M124 176V60"/></g><g fill="#f5f5f7"><circle cx="152" cy="76" r="8"/><circle cx="168" cy="100" r="8"/><circle cx="176" cy="128" r="8"/><g fill-opacity=".6"><circle cx="172" cy="48" r="8"/><circle cx="196" cy="76" r="8"/><circle cx="210" cy="108" r="8"/><circle cx="214" cy="142" r="8"/></g></g></svg><span>SoundTap</span>`;

const browser = await chromium.launch();

// The banner, at Play's size and at the app's (the same page at half the pixels).
const banner = async (scale, path) => {
  const ctx = await browser.newContext({
    viewport: { width: 1280, height: 720 },
    deviceScaleFactor: scale,
  });
  const page = await ctx.newPage();
  await page.setContent(bannerHtml);
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path });
  await ctx.close();
};
mkdirSync("/app/assets", { recursive: true });
mkdirSync("/app/fastlane/metadata/android/en-US/images", { recursive: true });
await banner(0.5, "/app/assets/tv-banner.png");
await banner(1, "/app/fastlane/metadata/android/en-US/images/tvBanner.png");

// A message of the app's own, so the same steps work in every language.
const say = (lang, key) => {
  const text = readFileSync(`/messages/${lang}.ts`, "utf8");
  const m = new RegExp(`^  ${key}: (['"])(.*?)\\1,?$`, "mu").exec(text);
  if (!m) throw new Error(`${lang}: no ${key}`);
  return m[2].replace(/\\(['"])/g, "$1");
};
const tap = (p, name) =>
  p
    .getByRole("button", { name, exact: true })
    .or(p.getByRole("menuitem", { name }))
    .or(p.getByRole("link", { name }))
    .first()
    .click();
const settle = (p) => p.waitForTimeout(800);
const nowPlaying = (p) =>
  p.getByText("Up Till Dawn (On The Move)").first().click();

const SCREENS = [
  async () => {},
  async (p) => {
    await nowPlaying(p);
  },
  async (p, lang) => {
    await nowPlaying(p);
    await settle(p);
    await tap(p, say(lang, "group"));
    await settle(p);
    for (const room of ["Keuken", "TV"]) {
      await p.getByRole("switch", { name: room }).click();
      await settle(p);
    }
  },
  async (p, lang) => {
    await tap(p, say(lang, "menu"));
    await p.waitForTimeout(500);
    await tap(p.getByRole("dialog").last(), new RegExp(say(lang, "settings")));
    await settle(p);
    await tap(p, new RegExp(say(lang, "integrations")));
  },
];

for (const [lang, [locale, tag]] of Object.entries(LANGS)) {
  for (const [kind, { width, height, scale }] of Object.entries(KINDS)) {
    const dir = `/app/fastlane/metadata/android/${locale}/images/${kind}`;
    rmSync(dir, { recursive: true, force: true });
    mkdirSync(dir, { recursive: true });
    for (const [i, steps] of SCREENS.entries()) {
      const ctx = await browser.newContext({
        viewport: { width, height },
        deviceScaleFactor: scale,
        colorScheme: "light",
        locale: tag,
      });
      const page = await ctx.newPage();
      await page.request.post("http://127.0.0.1:8080/api/demo/reset");
      await page.goto("http://127.0.0.1:8080/");
      await page.getByRole("button", { name: say(lang, "menu") }).waitFor();
      await page.waitForTimeout(1200);
      await steps(page, lang);
      await page.mouse.move(0, 0);
      await page.waitForTimeout(1200);
      await page.screenshot({
        path: `${dir}/${i + 1}.jpg`,
        type: "jpeg",
        quality: 82,
      });
      await ctx.close();
    }
  }
  console.log(lang);
}
await browser.close();
process.exit(0);
