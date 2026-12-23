// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { LANGS } from './lib/i18n';
import texts from './native/widget/launcher.json';
import { folderOf, iosWidgets, stringsXml } from '../widget-config';

describe('the widgets in Android’s own list', () => {
  it('have a name and a description in every language of the app', () => {
    expect(Object.keys(texts).sort()).toEqual(LANGS.map((l) => l.code).sort());
    for (const [lang, text] of Object.entries(texts)) {
      expect(Object.values(text).filter(Boolean)).toHaveLength(5);
      // An apostrophe or an ampersand would break Android's file.
      expect(Object.values(text).join('')).not.toMatch(/['&<]/u);
      expect(stringsXml(lang)).toContain(`<string name="widget_presets_label">${text.presets}<`);
    }
  });

  it('go where Android looks for a language, and in English for every other', () => {
    expect(['en', 'nl', 'zh-hans'].map(folderOf)).toEqual([
      'values',
      'values-b+nl',
      'values-b+zh+Hans',
    ]);
  });
});

describe('the widgets in an iPhone’s own list', () => {
  it('have a name in every language, by the name iOS has for it', () => {
    const { widgets } = iosWidgets();
    expect(widgets.map((w) => w.id)).toEqual(['presets', 'player']);
    for (const { displayName, description } of widgets) {
      expect(Object.keys(displayName)).toHaveLength(LANGS.length);
      expect(Object.keys(description)).toEqual(expect.arrayContaining(['nl', 'zh-Hans']));
    }
  });
});
