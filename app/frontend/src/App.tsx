// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { Crash } from './Crash';
import { PressPrompt } from './components/molecules/PressPrompt';
import { useLanguage } from './hooks/useLanguage';
import { useThemeMode } from './hooks/useThemeMode';
import { I18nContext } from './lib/i18n';
import { HomePage } from './pages/HomePage';
import { useBoot } from './shell/boot';
import { Gateway } from './shell/Gateway';
import { SafeArea } from './shell/SafeArea';
import { Splash } from './shell/Splash';
import { SystemBars } from './shell/SystemBars';
import { color } from './ui/tokens';
import { PixelHost } from './shell/PixelHost';
import { onReload } from './ui/reload';

// SoundTap, the same on the web page a speaker serves and in the app (ADR 0141): the app
// reaches its speakers through a gateway speaker (shell/Gateway), as the page does through
// the speaker that served it. What differs per platform is only how it starts: the shell.
const s = StyleSheet.create({ app: { flex: 1, backgroundColor: color.bg } });

function Root(): ReactElement {
  const i18n = useLanguage();
  return (
    <I18nContext.Provider value={i18n}>
      <SystemBars />
      <Crash>
        <Gateway>
          <HomePage />
        </Gateway>
      </Crash>
      <PressPrompt />
      <PixelHost />
    </I18nContext.Provider>
  );
}

function Shell(): ReactElement {
  const ready = useBoot();
  // reload() mounts everything afresh where the platform cannot load the page anew.
  const [round, setRound] = useState(0);
  useEffect(() => onReload(() => setRound((n) => n + 1)), []);
  // A new colour scheme starts the app again in it.
  useThemeMode();
  // The splash covers the start and fades once the app is ready; a reload does not show it
  // again.
  return (
    <SafeArea>
      <View style={s.app}>
        {ready && <Root key={round} />}
        <Splash ready={ready} />
      </View>
    </SafeArea>
  );
}

// Crash once more around everything, so an error outside the pages (the bars, the prompts,
// the language or the start itself) still shows the crash page instead of a blank one.
export default function App(): ReactElement {
  return (
    <Crash>
      <Shell />
    </Crash>
  );
}
