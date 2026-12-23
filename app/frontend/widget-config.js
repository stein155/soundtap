// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The home screen widgets in the Android app's build: their sizes for the launcher, and their
// names in its list of widgets. What they draw and do is in src/native/widget.
const { mkdirSync, writeFileSync } = require('node:fs');
const { join } = require('node:path');
const { withDangerousMod, withPlugins } = require('expo/config-plugins');
const texts = require('./src/native/widget/launcher.json');

const HALF_HOUR = 30 * 60 * 1000;

// The names are the ones src/native/widget/update.ts draws by.
const WIDGETS = [
  {
    name: 'Presets',
    label: '@string/widget_presets_label',
    description: texts.en.presetsText,
    previewImage: './assets/widget-presets.png',
    minWidth: '250dp',
    minHeight: '180dp',
    targetCellWidth: 4,
    targetCellHeight: 2,
    resizeMode: 'horizontal|vertical',
  },
  {
    name: 'Player',
    label: '@string/widget_player_label',
    description: texts.en.playerText,
    previewImage: './assets/widget-player.png',
    minWidth: '250dp',
    minHeight: '50dp',
    targetCellWidth: 4,
    targetCellHeight: 1,
    resizeMode: 'horizontal',
  },
];

const entry = (name, text) => `  <string name="${name}">${text}</string>\n`;

// Android takes the folder of the phone's language, and values/ for every other one. The
// descriptions in English are the library's own (description, above).
function stringsXml(lang) {
  const { presets, presetsText, player, playerText } = texts[lang];
  const described =
    lang === 'en'
      ? ''
      : entry('widget_presets_description', presetsText) +
        entry('widget_player_description', playerText);
  return `<?xml version="1.0" encoding="utf-8"?>\n<resources>\n${
    entry('widget_presets_label', presets) + entry('widget_player_label', player) + described
  }</resources>\n`;
}

// "zh-hans" is values-b+zh+Hans there.
function folderOf(lang) {
  if (lang === 'en') return 'values';
  const [language, script] = lang.split('-');
  return `values-b+${language}${script ? `+${script[0].toUpperCase()}${script.slice(1)}` : ''}`;
}

function withWidgets(config) {
  config = withPlugins(config, [
    [
      'react-native-android-widget',
      {
        widgets: WIDGETS.map((widget) => ({
          ...widget,
          updatePeriodMillis: HALF_HOUR,
          widgetFeatures: 'reconfigurable',
        })),
      },
    ],
  ]);
  return withDangerousMod(config, [
    'android',
    (mod) => {
      const res = join(mod.modRequest.platformProjectRoot, 'app/src/main/res');
      for (const lang of Object.keys(texts)) {
        const folder = join(res, folderOf(lang));
        mkdirSync(folder, { recursive: true });
        writeFileSync(join(folder, 'widgets.xml'), stringsXml(lang));
      }
      return mod;
    },
  ]);
}

module.exports = { withWidgets, stringsXml, folderOf };
