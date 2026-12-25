// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A message with its values filled in, for index.ts and index.native.ts.

// Values for {placeholders} in a message: t('groupOf', { name: 'Kitchen' }).
export type Vars = Record<string, string | number>;

const interpolate = (text: string, vars?: Vars) =>
  vars
    ? text.replace(/\{(?<name>\w+)\}/gu, (match, name: string) =>
        name in vars ? String(vars[name]) : match
      )
    : text;

// A number's own words, in the ICU form translators know:
// {n, plural, one {# minute} other {# minutes}}. The forms are those Intl.PluralRules names
// (zero, one, two, few, many, other) or =N for one number; # is the number.
const PLURAL =
  /\{(?<name>\w+)\s*,\s*plural\s*,(?<forms>(?:\s*(?:=\d+|zero|one|two|few|many|other)\s*\{[^{}]*\})+)\s*\}/gu;
const FORM = /(?<form>=\d+|zero|one|two|few|many|other)\s*\{(?<text>[^{}]*)\}/gu;

function plurals(text: string, lang: string, vars?: Vars): string {
  if (!vars) return text;
  return text.replace(PLURAL, (match, name: string, forms: string) => {
    const n = Number(vars[name]);
    if (!(name in vars) || Number.isNaN(n)) return match;
    const said = new Map([...forms.matchAll(FORM)].map((m) => [m[1], m[2]]));
    const form =
      said.get(`=${n}`) ?? said.get(new Intl.PluralRules(lang).select(n)) ?? said.get('other');
    return form === undefined ? match : form.replaceAll('#', String(n));
  });
}

// The message with its plural forms chosen, then its {placeholders} filled.
export const format = (text: string, lang: string, vars?: Vars): string =>
  interpolate(plurals(text, lang, vars), vars);
