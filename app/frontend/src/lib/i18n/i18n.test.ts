// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeAll, describe, it, expect } from 'vitest';
import {
  detectInitialLang,
  makeT,
  isSupportedLang,
  loadLanguage,
  shownLang,
  DEFAULT_LANG,
  LANGS,
  type I18nKey,
} from '.';
const files = import.meta.glob<{ default: Record<string, string> }>('./messages/*.ts', {
  eager: true,
});
const I18N = new Map(
  Object.entries(files).map(([path, file]) => [path.replace(/.*\/|\.ts$/gu, ''), file.default])
);
// One language's messages; a language without a file fails the test.
const messages = (lang: string): Record<string, string> => {
  const found = I18N.get(lang);
  if (!found) throw new Error(`no messages/${lang}.ts`);
  return found;
};

describe('makeT', () => {
  beforeAll(async () => Promise.all(['de', 'fr', 'nl'].map(loadLanguage)));

  it('returns strings in the requested language', () => {
    const t = makeT('en');
    expect(t('settings')).toBe('Settings');
    expect(t('liveShort')).toBe('Live');
  });

  it('translates the same key differently per language', () => {
    expect(makeT('nl')('settings')).toBe('Instellingen');
    expect(makeT('de')('settings')).toBe('Einstellungen');
    expect(makeT('fr')('settings')).toBe('Paramètres');
  });

  it('falls back to English for an unknown language', () => {
    expect(DEFAULT_LANG).toBe('en');
    expect(makeT('xx')('settings')).toBe('Settings');
  });

  // English is the fallback, so it is in the main bundle: a language whose chunk was
  // never fetched (or failed to arrive) shows English, not raw keys.
  it('shows English for a language that was not loaded', () => {
    expect(shownLang('ja')).toBe('en');
    expect(makeT('ja')('settings')).toBe('Settings');
  });

  it('returns the key itself when it is unknown in every dictionary', () => {
    // A key from outside the type, as stale stored data could hold: unchecked JSON.
    const stale: I18nKey = JSON.parse('"nope_not_a_key"');
    expect(makeT('en')(stale)).toBe('nope_not_a_key');
  });
});

describe('interpolation', () => {
  it('fills {placeholders} and leaves unknown ones visible', () => {
    const t = makeT('en');
    expect(t('groupOf', { name: 'Kitchen' })).toBe('Kitchen group');
    expect(t('groupOf')).toBe('{name} group');
  });
});

// A number's word follows the number: "1 minute", "5 minutes", Romanian "20 de minute".
describe('plurals', () => {
  beforeAll(async () => Promise.all(['ro', 'pt', 'de'].map(loadLanguage)));

  it.each([
    ['en', 'podUsual', { n: 1 }, 'Usually about 1 minute'],
    ['en', 'podUsual', { n: 25 }, 'Usually about 25 minutes'],
    ['en', 'alarmSoftDesc', { n: 20, minutes: 1 }, 'To volume 20 in 1 minute'],
    ['de', 'alarmSoftDesc', { n: 20, minutes: 5 }, 'In 5 Minuten auf Lautstärke 20'],
    ['ro', 'alarmSoftDesc', { n: 20, minutes: 1 }, 'La volumul 20 în 1 minut'],
    ['ro', 'alarmSoftDesc', { n: 20, minutes: 5 }, 'La volumul 20 în 5 minute'],
    ['ro', 'alarmSoftDesc', { n: 20, minutes: 20 }, 'La volumul 20 în 20 de minute'],
    ['pt', 'podLeft', { n: 1 }, 'falta 1 min'],
    ['pt', 'podLeft', { n: 3 }, 'faltam 3 min'],
  ] as const)('%s %s %o', (lang, key, vars, said) => {
    expect(makeT(lang)(key, vars)).toBe(said);
  });

  // A plural a translator wrote that the parser does not take would show its raw form.
  const isKey = (key: string): key is I18nKey => key in messages('en');
  it('resolves every plural in every language', async () => {
    const langs = LANGS.map((l) => l.code);
    await Promise.all(langs.map(loadLanguage));
    const raw: string[] = [];
    for (const lang of langs) {
      for (const [key, value] of Object.entries(messages(lang))) {
        if (!value.includes('plural') || !isKey(key)) continue;
        const vars = Object.fromEntries(
          [...value.matchAll(/\{(?<name>\w+)/gu)].map((m) => [m.groups?.['name'] ?? '', 0])
        );
        for (const n of [0, 1, 2, 5, 21, 100]) {
          for (const name of Object.keys(vars)) vars[name] = n;
          const said = makeT(lang)(key, vars);
          if (/[{}#]|plural/u.test(said)) raw.push(`${lang}.${key} (${n}): ${said}`);
        }
      }
    }
    expect(raw).toEqual([]);
  });

  // Hungarian glues its endings to a number by how the number sounds (20-as, 60-as, 5-ös): a
  // fixed one after a placeholder is wrong for some numbers. -ig and -kor fit every number.
  it('glues no fixed Hungarian ending to a number', () => {
    const glued = Object.entries(messages('hu')).filter(([, v]) =>
      /\}-(?!(?:ig|kor)(?!\p{L}))/u.test(v)
    );
    expect(glued).toEqual([]);
  });
});

describe('a label with a name in it', () => {
  beforeAll(async () => loadLanguage('tr'));

  // Turkish puts the name first where English puts it last: the name has its own place in
  // each sentence, and is not glued behind a word.
  it.each([
    ['volumeOf', 'Mutfak ses düzeyi'],
    ['playWhat', 'Çal: Mutfak'],
    ['connectingWhat', 'Bağlanılıyor: Mutfak'],
    ['undoOn', 'Mutfak: geri al'],
    ['removeWhat', 'Kaldır: Mutfak'],
    ['wifiForgetNamed', 'Mutfak ağını unut'],
    ['forgetNamed', 'Unut: Mutfak'],
  ] as const)('%s', (key, text) => {
    expect(makeT('tr')(key, { name: 'Mutfak' })).toBe(text);
    const without = LANGS.map((l) => l.code).filter(
      (lang) => !(messages(lang)[key] ?? '').includes('{name}')
    );
    expect(without).toEqual([]);
  });

  it('has a place for a preset’s state and for a volume’s number', () => {
    expect(makeT('tr')('presetState', { slot: 2, state: 'Boş' })).toBe('2. ön ayar, Boş');
    expect(makeT('tr')('volumeNumber', { n: 20 })).toBe('Ses düzeyi 20');
  });
});

describe('dictionaries', () => {
  it('has the number in every language’s numbered preset', () => {
    const without = LANGS.map((l) => l.code).filter(
      (lang) => !(messages(lang)['presetNumber'] ?? '').includes('{slot}')
    );
    expect(without).toEqual([]);
  });

  it('every language ships every key (no silent fallbacks)', () => {
    const langs = LANGS.map((l) => l.code);
    const reference = Object.keys(messages(DEFAULT_LANG)).sort();
    for (const lang of langs) {
      expect(Object.keys(messages(lang)).sort(), `keys for ${lang}`).toEqual(reference);
    }
  });

  // The Speaker settings page names no source or app (owner, 2026-12-26): the maximum volume
  // and what is wrong say it in general terms.
  it('names no source or app in the maximum volume and the checks', () => {
    const keys = ['maxVolumeHint', 'check_spotify', 'check_airplay'];
    const named = LANGS.flatMap((l) =>
      keys
        .filter((key) => /Spotify|AirPlay|Bluetooth|蓝牙|藍牙/u.test(messages(l.code)[key] ?? ''))
        .map((key) => `${l.code}.${key}`)
    );
    expect(named).toEqual([]);
  });
});

// The sources that show text, tests and dictionaries left out.
const sources = import.meta.glob<string>(
  ['../../**/*.{ts,tsx}', '!./messages/*', '!../../**/*.test.{ts,tsx}', '!../../test/**'],
  { query: '?raw', import: 'default', eager: true }
);

describe('keys in use', () => {
  // A string no screen shows is still translated in every language, and drifts from what
  // the app says. A key counts as used where the sources name it in quotes.
  it('every key is shown somewhere', () => {
    const text = Object.values(sources).join('\n');
    const unused = Object.keys(messages(DEFAULT_LANG)).filter(
      (key) => !["'", '"', '`'].some((q) => text.includes(`${q}${key}${q}`))
    );
    expect(unused).toEqual([]);
  });
});

describe('detectInitialLang', () => {
  const browser = (languages: string[]) =>
    Object.defineProperty(window.navigator, 'languages', { value: languages, configurable: true });

  it.each([
    ['zh-CN', 'zh-hans'],
    ['zh-SG', 'zh-hans'],
    ['zh', 'zh-hans'],
    ['zh-TW', 'zh-hant'],
    ['zh-Hant-HK', 'zh-hant'],
    ['no', 'nb'],
    ['nn-NO', 'nb'],
    ['pt-PT', 'pt'],
  ])('reads %s as %s', (tag, lang) => {
    browser([tag]);
    expect(detectInitialLang()).toBe(lang);
  });

  it('takes the first language the browser prefers that we have', () => {
    browser(['xx-YY', 'de-AT', 'fr']);
    expect(detectInitialLang()).toBe('de');
  });

  it('is English when the browser prefers nothing we have', () => {
    browser(['xx-YY']);
    Object.defineProperty(window.navigator, 'language', { value: 'xx', configurable: true });
    expect(detectInitialLang()).toBe('en');
  });
});

describe('isSupportedLang', () => {
  it('accepts shipped languages and rejects others', () => {
    expect(isSupportedLang('en')).toBe(true);
    expect(isSupportedLang('nl')).toBe(true);
    expect(isSupportedLang('zz')).toBe(false);
  });
});

// A language speaks to the owner one way: formally in German, French, Hungarian, Romanian,
// Greek and Slovenian, as most of their strings do, and Portuguese as spoken in Brazil
// (pt-BR, as TuneIn is asked). A string in the other form reads as if another app spoke.
// The words below are the other form's, as they slipped in once; whole words only.
// Romanian buttons keep the short imperative (Deschide, Alege) its apps use.
describe('one voice per language', () => {
  const OTHER_VOICE: Record<string, string> = {
    de: 'du|Du|dich|dir|dein\\p{L}*|kannst|musst|hast|bist|willst|[Tt]ippe|[Ss]tarte|[Öö]ffne|[Ww]ähle|Ziehe|Schicke|Füge',
    fr: 'tu|ta|tes|toi|te',
    hu: 'Koppints|Indítsd|Nyisd|válaszd|Húzd|dugd|Küldd|Add|Állítsd|megteheted|szeretnéd|választhatsz|számítógéped|telefonod',
    ro: 'tale|tău|tăi|vrei|poți|apeși|te-ai|l-ai|Setează|Actualizează acest|Caută podcastul|Repornește difuzorul\\.|Deschide Wi-Fi și|Scoate|Trimite pachetul|Adaugă-l|Încearcă|urmărește-l|Pune|Oprește-l|te trezește',
    el: 'σου',
    sl: 'izbereš',
    pt: 'ficheiro|telemóvel|coluna|definições|[Nn]um|[Nn]uma|router|comando remoto|comando à distância',
  };

  it.each(Object.entries(OTHER_VOICE))('%s keeps to one form', (lang, words) => {
    const other = new RegExp(`(?<!\\p{L})(?:${words})(?!\\p{L})`, 'u');
    const off = Object.entries(messages(lang))
      .filter(([, value]) => other.test(value))
      .map(([key, value]) => `${key}: ${value}`);
    expect(off).toEqual([]);
  });
});

// Key parity above proves no key is missing. These two catch the other way a
// language ends up showing English: a key that exists but was never translated.
describe('translation quality', () => {
  const langs = LANGS.map((l) => l.code);

  it('has no empty values', () => {
    const empty: string[] = [];
    for (const lang of langs) {
      for (const [key, value] of Object.entries(messages(lang))) {
        if (typeof value !== 'string' || value.trim() === '') empty.push(`${lang}.${key}`);
      }
    }
    expect(empty).toEqual([]);
  });

  // Values that are legitimately identical to English: product and protocol names,
  // and words spelled the same in the target language ("Offline" in Dutch and
  // German, "Latitude" in French, "General" in Spanish). Anything else that matches
  // English is treated as a forgotten translation.
  const shared = new Set([
    // Words the Radio v3 design keeps as-is in more than one language.
    'host',
    'broker',
    'topics',
    'normal',
    'in',
    'charts',
    'app',
    'radios',
    'station',
    'stations',
    'active',
    'source',
    'diagnostics',
    'kernel',
    'modules',
    'firmware',
    // The release names (ADR 0140) and the word in languages that spell it the same.
    'soundtap',
    'soundtap app',
    'version',
    'wifi',
    'mqtt',
    'upnp',
    'airplay',
    'bluetooth',
    'hdmi',
    'spotify',
    'albums',
    'playlists',
    'songs',
    'aux',
    'tv',
    'tunein',
    'snapcast',
    'url',
    'ip',
    'hostname',
    'port',
    'reset',
    'standby',
    'stereo',
    'mono',
    'balance',
    'bass',
    'presets',
    'radio',
    'status',
    'model',
    'volume',
    'start',
    'stop',
    'pause',
    'no',
    'ok',
    'audio',
    'server',
    'servers',
    'media',
    'update',
    'updates',
    'software',
    'system',
    'display',
    'clock',
    'format',
    'language',
    'latency',
    'delay',
    'name',
    'version',
    'offline',
    'ethernet',
    'menu',
    'live',
    'vol',
    'signal',
    'latitude',
    'longitude',
    'excellent',
    'general',
    'speaker',
    'speakers',
    'ok',
    'extra speakers', // nl: the Bose app's word
    'n min',
    // Loanwords and cognates in the stock languages.
    'alarm',
    'buffering',
    'direct',
    'download',
    'for',
    'just for you',
    'password',
    'smart home',
    'stream url',
    'singles', // de, fr, nl
    'scene', // da, nb
    'minutes', // fr
    'compilations', // fr
    'tone',
    'podcast', // da, de, fr, nl and more
    'podcasts',
    'api key', // Spotify's own name for the Soloist key, in every language
    'preset slot', // "Preset {slot}" in de, it, nl: the word Bose's app uses
    'preset slot state', // the same, with what is on it
    'update  name', // "Update · {name}" in de and nl
    'volume n', // "volume {n}" in af, fr, it, nl, pt
    'problem what', // "Problem: {what}" in da, de, nb, pl, sv
  ]);

  it('does not silently reuse the English string', () => {
    const untranslated: string[] = [];
    for (const lang of langs) {
      if (lang === 'en') continue;
      for (const [key, value] of Object.entries(messages(lang))) {
        const en = messages('en')[key];
        if (!en || en !== value) continue;
        const word = value
          .toLowerCase()
          .replace(/[^a-z ]/gu, '')
          .trim();
        if (shared.has(word)) continue;
        untranslated.push(`${lang}.${key} ("${value}")`);
      }
    }
    // All at once: fixing one failure per run is how gaps accumulate.
    expect(untranslated).toEqual([]);
  });
});
