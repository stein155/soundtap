// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Composes the Google Play phone screenshots: the store's usual layout (a big headline on a
// solid colour, the app in a phone that runs off the bottom), in Stockholm's look (ADR 0142):
// black, white and Stockholm's grey, Montserrat in heavy capitals, and the now-playing slide
// dark as that screen is. Run inside the Playwright image with /shots (the emulator's screens:
// <lang>/<screen>.png), /captions (app/frontend/fastlane/captions), /assets (docs/assets),
// /fonts (the app's @expo-google-fonts/montserrat, whose files cover the Latin extensions and
// Cyrillic the site's subset leaves out) and /out (app/frontend/fastlane/metadata/android) mounted. Writes
// /out/<Play locale>/images/phoneScreenshots/<n>.png, 1080 × 1920.
import { chromium } from "playwright";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  rmSync,
} from "node:fs";

// The app's languages as Play names its listings.
const PLAY = {
  af: "af",
  cs: "cs-CZ",
  da: "da-DK",
  de: "de-DE",
  el: "el-GR",
  en: "en-US",
  es: "es-ES",
  fi: "fi-FI",
  fr: "fr-FR",
  hu: "hu-HU",
  it: "it-IT",
  ja: "ja-JP",
  ko: "ko-KR",
  nb: "no-NO",
  nl: "nl-NL",
  pl: "pl-PL",
  pt: "pt-BR",
  ro: "ro",
  ru: "ru-RU",
  sl: "sl",
  sv: "sv-SE",
  th: "th",
  tr: "tr-TR",
  "zh-hans": "zh-CN",
  "zh-hant": "zh-TW",
};

// In the order the store shows them: SoundTap introduced over the question to install it,
// then the music. Each on its colour: Stockholm's grey for the install, black where SoundTap
// has taken over, and the now-playing slide on its own dark wash.
const SCREENS = [
  {
    name: "confirm",
    caption: "intro",
    sub: "introSub",
    bg: "#ebebeb",
    ink: "#111",
    logo: true,
  },
  { name: "home", caption: "home", bg: "#111", ink: "#f5f5f7" },
  {
    name: "now",
    caption: "now",
    bg: "linear-gradient(#3a2a24, #0b0b0c 70%)",
    ink: "#f5f5f7",
  },
];

const face = (weight, file) =>
  `@font-face{font-family:Montserrat;font-weight:${weight};src:url(data:font/ttf;base64,${readFileSync(`/fonts/${file}`).toString("base64")})}`;
const fonts =
  face(500, "500Medium/Montserrat_500Medium.ttf") +
  face(800, "800ExtraBold/Montserrat_800ExtraBold.ttf");
const png = (path) =>
  `data:image/png;base64,${readFileSync(path).toString("base64")}`;
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;");

// The mark of logo.svg (as compose.mjs draws it) and the name beside it.
const logo = (ink) =>
  `<div class="brand"><svg width="64" height="64" viewBox="60 40 162 172" aria-hidden="true"><g fill="none" stroke="${ink}" stroke-width="16" stroke-linecap="round"><circle cx="96" cy="176" r="28"/><path d="M124 176V60"/></g><g fill="${ink}"><circle cx="152" cy="76" r="8"/><circle cx="168" cy="100" r="8"/><circle cx="176" cy="128" r="8"/><g fill-opacity=".6"><circle cx="172" cy="48" r="8"/><circle cx="196" cy="76" r="8"/><circle cx="210" cy="108" r="8"/><circle cx="214" cy="142" r="8"/></g></g></svg><span>SoundTap</span></div>`;

const page = await (
  await chromium.launch()
).newPage({
  viewport: { width: 1080, height: 1920 },
});

for (const lang of readdirSync("/shots")) {
  const locale = PLAY[lang];
  if (!locale) continue;
  const captions = JSON.parse(readFileSync(`/captions/${lang}.json`, "utf8"));
  // Capitals only where the script has them; CJK and Thai keep their size by weight alone.
  const caps = !/^(ja|ko|th|zh)/.test(lang);
  const dir = `/out/${locale}/images/phoneScreenshots`;
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir, { recursive: true });
  let n = 0;
  for (const s of SCREENS) {
    const shot = `/shots/${lang}/${s.name}.png`;
    if (!existsSync(shot)) continue;
    n += 1;
    await page.setContent(`<!doctype html><html lang="${lang}"><style>
${fonts}
*{box-sizing:border-box;margin:0}
body{width:1080px;height:1920px;overflow:hidden;background:${s.bg};color:${s.ink};
  font-family:Montserrat,"Noto Sans","Noto Sans CJK SC","WenQuanYi Zen Hei","IPAGothic",
  "TlwgTypo","Loma",sans-serif;-webkit-font-smoothing:antialiased;position:relative}
.head{position:absolute;left:0;right:0;top:0;height:${s.sub ? 760 : 520}px;display:flex;
  flex-direction:column;align-items:center;justify-content:center;gap:${s.sub ? 26 : 34}px;padding:0 70px}
.brand{display:flex;align-items:center;gap:14px;font-weight:800;font-size:44px;
  letter-spacing:-.02em}
h1{text-align:center;font-weight:800;font-size:${s.sub ? (caps ? 64 : 72) : caps ? 84 : 92}px;line-height:1.04;
  letter-spacing:${caps ? "-.01em" : "0"};${caps ? "text-transform:uppercase;" : ""}
  text-wrap:balance}
p{text-align:center;font-weight:500;font-size:${caps ? 40 : 44}px;line-height:1.3;opacity:.75;
  max-width:860px;text-wrap:balance}
.phone{position:absolute;left:50%;top:${s.sub ? 780 : 560}px;width:840px;
  transform:translateX(-50%);padding:24px 24px 0;border-radius:96px 96px 0 0;background:#0b0b0c;
  box-shadow:0 0 0 3px rgba(255,255,255,.08),0 50px 100px -30px rgba(0,0,0,.45)}
.phone img{display:block;width:100%;border-radius:74px 74px 0 0}
</style><div class="head">${s.logo ? logo(s.ink) : ""}<h1>${esc(captions[s.caption])}</h1>${s.sub ? `<p>${esc(captions[s.sub])}</p>` : ""}</div>
<div class="phone"><img src="${png(shot)}"></div>`);
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({ path: `${dir}/${n}.png` });
  }
  console.log(`${locale}: ${n}`);
}
process.exit(0);
