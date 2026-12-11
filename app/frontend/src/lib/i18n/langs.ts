// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The languages the UI has, shared by the web (index.ts) and the app (index.native.ts).

// Each with the locale TuneIn's Browse.ashx expects, so category names ("By Location",
// ...) come back translated. TuneIn carries it into the child URLs it returns.
export const LANGS = [
  { code: 'af', label: 'Afrikaans', tuneIn: 'af-ZA' },
  { code: 'cs', label: 'Čeština', tuneIn: 'cs-CZ' },
  { code: 'da', label: 'Dansk', tuneIn: 'da-DK' },
  { code: 'de', label: 'Deutsch', tuneIn: 'de-DE' },
  { code: 'en', label: 'English', tuneIn: 'en-US' },
  { code: 'es', label: 'Español', tuneIn: 'es-ES' },
  { code: 'fr', label: 'Français', tuneIn: 'fr-FR' },
  { code: 'it', label: 'Italiano', tuneIn: 'it-IT' },
  { code: 'hu', label: 'Magyar', tuneIn: 'hu-HU' },
  { code: 'nl', label: 'Nederlands', tuneIn: 'nl-NL' },
  { code: 'nb', label: 'Norsk', tuneIn: 'nb-NO' },
  { code: 'pl', label: 'Polski', tuneIn: 'pl-PL' },
  { code: 'pt', label: 'Português', tuneIn: 'pt-BR' },
  { code: 'ro', label: 'Română', tuneIn: 'ro-RO' },
  { code: 'sl', label: 'Slovenščina', tuneIn: 'sl-SI' },
  { code: 'fi', label: 'Suomi', tuneIn: 'fi-FI' },
  { code: 'sv', label: 'Svenska', tuneIn: 'sv-SE' },
  { code: 'tr', label: 'Türkçe', tuneIn: 'tr-TR' },
  { code: 'el', label: 'Ελληνικά', tuneIn: 'el-GR' },
  { code: 'ru', label: 'Русский', tuneIn: 'ru-RU' },
  { code: 'th', label: 'ไทย', tuneIn: 'th-TH' },
  { code: 'ja', label: '日本語', tuneIn: 'ja-JP' },
  { code: 'ko', label: '한국어', tuneIn: 'ko-KR' },
  { code: 'zh-hans', label: '简体中文', tuneIn: 'zh-CN' },
  { code: 'zh-hant', label: '繁體中文', tuneIn: 'zh-TW' },
];

export const tuneInLocale = (lang: string): string =>
  LANGS.find((l) => l.code === lang)?.tuneIn ?? 'en-US';

// A browser's language tag as ours. As in stock, plain zh and the mainland read simplified.
export function langOfTag(tag: string): string {
  const [base = '', region] = tag.toLowerCase().split('-');
  if (base === 'no' || base === 'nn') return 'nb';
  if (base !== 'zh') return base;
  return !region || ['cn', 'sg', 'hans'].includes(region) ? 'zh-hans' : 'zh-hant';
}

// The language the UI shows now, for text built outside a component (lib/api/playback.ts
// likedName). hooks/useLanguage keeps it.
let current = 'en';

export function currentLang(): string {
  // On the web the page's own lang attribute, which useLanguage sets too.
  if (typeof document !== 'undefined' && document.documentElement.lang) {
    return document.documentElement.lang;
  }
  return current;
}

export function setCurrentLang(lang: string): void {
  current = lang;
}
