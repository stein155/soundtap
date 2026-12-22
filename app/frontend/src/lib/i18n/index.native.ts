// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// index.ts for the app. The web fetches a language when it is chosen (import.meta.glob,
// which only Vite has); the app carries them all, so this imports every message file and
// keeps the rest of index.ts's interface.
import { getLocales } from 'expo-localization';
import { createContext, useContext } from 'react';
import { langOfTag } from './langs';
import en, { type I18nKey, type Messages } from './messages/en';
import af from './messages/af';
import cs from './messages/cs';
import da from './messages/da';
import de from './messages/de';
import el from './messages/el';
import es from './messages/es';
import fi from './messages/fi';
import fr from './messages/fr';
import hu from './messages/hu';
import it from './messages/it';
import ja from './messages/ja';
import ko from './messages/ko';
import nb from './messages/nb';
import nl from './messages/nl';
import pl from './messages/pl';
import pt from './messages/pt';
import ro from './messages/ro';
import ru from './messages/ru';
import sl from './messages/sl';
import sv from './messages/sv';
import th from './messages/th';
import tr from './messages/tr';
import zhhans from './messages/zh-hans';
import zhhant from './messages/zh-hant';

export type { I18nKey } from './messages/en';
export { LANGS, currentLang, setCurrentLang, tuneInLocale } from './langs';

const MESSAGES: Record<string, Messages> = {
  en,
  af,
  cs,
  da,
  de,
  el,
  es,
  fi,
  fr,
  hu,
  it,
  ja,
  ko,
  nb,
  nl,
  pl,
  pt,
  ro,
  ru,
  sl,
  sv,
  th,
  tr,
  'zh-hans': zhhans,
  'zh-hant': zhhant,
};

export const DEFAULT_LANG = 'en';

export type Vars = Record<string, string | number>;
export type TranslateFn = (key: I18nKey, vars?: Vars) => string;

export const isSupportedLang = (code: string): boolean => code in MESSAGES;

// Every language ships with the app: loading one has nothing to wait for.
export async function loadLanguage(lang: string): Promise<void> {
  if (!isSupportedLang(lang)) throw new Error(`no messages for ${lang}`);
  return Promise.resolve();
}

export const shownLang = (lang: string): string => (isSupportedLang(lang) ? lang : DEFAULT_LANG);

// The phone's preferred language when it is one we have, else English.
export function detectInitialLang(): string {
  for (const locale of getLocales()) {
    const lang = langOfTag(locale.languageTag);
    if (isSupportedLang(lang)) return lang;
  }
  return DEFAULT_LANG;
}

const interpolate = (text: string, vars?: Vars) =>
  vars
    ? text.replace(/\{(?<name>\w+)\}/gu, (match, name: string) =>
        name in vars ? String(vars[name]) : match
      )
    : text;

export function makeT(lang: string): TranslateFn {
  const messages: Partial<Messages> = MESSAGES[lang] ?? en;
  return (key, vars) => interpolate(messages[key] ?? en[key], vars);
}

export interface I18n {
  t: TranslateFn;
  lang: string;
  setLang: (lang: string) => void;
  langFailed: boolean;
}

export const I18nContext = createContext<I18n>({
  t: makeT(DEFAULT_LANG),
  lang: DEFAULT_LANG,
  setLang: () => {
    // Outside a provider there is no language to change.
  },
  langFailed: false,
});
export const useI18n = (): I18n => useContext(I18nContext);
