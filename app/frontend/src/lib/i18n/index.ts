// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Translation lookup for the UI. LANGS is the language picker (each language named in
// itself); the chosen language is kept per browser (see hooks/useLanguage).
import { createContext, useContext } from 'react';
import en, { type I18nKey, type Messages } from './messages/en';

import { LANGS, langOfTag } from './langs';

export type { I18nKey } from './messages/en';
export { LANGS, currentLang, setCurrentLang, tuneInLocale } from './langs';

export const DEFAULT_LANG = 'en';

// English is always there, as the reference and the fallback. The rest are fetched when
// chosen, so a page does not carry every language for every visitor.
const LOADERS = import.meta.glob<{ default: Messages }>(['./messages/*.ts', '!./messages/en.ts']);
const loaded: Partial<Record<string, Messages>> = { en };

export async function loadLanguage(lang: string): Promise<void> {
  if (loaded[lang]) return;
  const load = LOADERS[`./messages/${lang}.ts`];
  if (!load) throw new Error(`no messages for ${lang}`);
  // eslint-disable-next-line require-atomic-updates -- two loads of one language store the same messages
  loaded[lang] = (await load()).default;
}

// The language a page can actually show: one whose chunk failed to load falls back.
export const shownLang = (lang: string): string => (loaded[lang] ? lang : DEFAULT_LANG);

// Values for {placeholders} in a message: t('groupOf', { name: 'Kitchen' }).
export type Vars = Record<string, string | number>;
export type TranslateFn = (key: I18nKey, vars?: Vars) => string;

export const isSupportedLang = (code: string): boolean => LANGS.some((l) => l.code === code);

// The browser's preferred language when it is one we have, else English.
export function detectInitialLang(): string {
  const candidates =
    typeof navigator === 'undefined' ? [] : [...navigator.languages, navigator.language];
  for (const candidate of candidates) {
    const lang = langOfTag(candidate || '');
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
  const messages: Partial<Messages> = loaded[shownLang(lang)] ?? en;
  return (key, vars) => interpolate(messages[key] ?? key, vars);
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
