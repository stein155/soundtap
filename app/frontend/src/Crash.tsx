// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Component, useState, type ErrorInfo, type ReactElement, type ReactNode } from 'react';
import { Platform, ScrollView, Text, View } from 'react-native';
import { Button } from './components/atoms/Button';
import { o } from './components/organisms/OfflinePage/look';
import { getSupportBundle } from './lib/api/settings';
import { failureText } from './lib/failure';
import { dismissLaunchScreen } from './lib/launchScreen';
import { currentLang } from './lib/i18n/langs';
import { makeT, type TranslateFn } from './lib/i18n';
import { saveBlob } from './lib/saveBlob';
import { Tap } from './ui/Tap';
import { mono } from './ui/tokens';
import { reload } from './ui/reload';

// The last line of defence: one bad payload must not leave a blank screen, the Wi-Fi setup
// page in the speaker's own access point included. Drawn in the offline page's look, in the
// language last shown: the messages already loaded are read straight from lib/i18n, so the
// page needs nothing of what just failed.
// eslint-disable-next-line react/require-optimization -- a boundary must not skip its children's renders
export class Crash extends Component<{ children: ReactNode }, { error?: Error }> {
  public override state: { error?: Error } = {};

  public static getDerivedStateFromError(error: Error): { error: Error } {
    return { error };
  }

  public override componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error(error, info.componentStack);
    // A crash before the first render leaves index.html's launch screen over this page.
    if (typeof document !== 'undefined') dismissLaunchScreen();
  }

  public override render(): ReactNode {
    const { error } = this.state;
    const { children } = this.props;
    if (!error) return children;
    return <CrashPage message={error.message} t={makeT(currentLang())} />;
  }
}

function CrashPage({
  message,
  t,
}: {
  readonly message: string;
  readonly t: TranslateFn;
}): ReactElement {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  // The zip waiting for a fresh press to reach the share sheet (saveBlob).
  const [save, setSave] = useState<(() => Promise<void>) | null>(null);
  const fail = (e: unknown) => {
    setProblem(failureText(e, t('supportBundleFailed'), t));
  };
  const download = async () => {
    setBusy(true);
    setProblem('');
    setSave(null);
    try {
      const { blob, name } = await getSupportBundle('');
      const later = await saveBlob(blob, name);
      if (later) setSave(() => later);
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <ScrollView role="alert" style={o.page} contentContainerStyle={o.pageIn}>
      <View style={o.bar} />
      <View style={o.head}>
        <Text role="heading" aria-level={1} style={o.title}>
          {t('crashTitle')}
        </Text>
        <Text style={o.text}>{t('crashHint')}</Text>
        <Text selectable style={[o.text, mono, { fontSize: 12 }]}>
          {message}
        </Text>
      </View>
      <View style={o.actions}>
        <Tap onPress={reload} style={o.primary}>
          <Text style={o.primaryText}>{t('reloadNow')}</Text>
        </Tap>
        {/* The speaker's support bundle says what went wrong on the speaker; a crash of the
            app's own code is not in it, so the app does not offer it. */}
        {Platform.OS === 'web' && (
          <Button
            variant="ghost"
            style={o.other}
            onPress={() => {
              void download();
            }}
            disabled={busy}
            busy={busy}
          >
            {t('diagnostics')}
          </Button>
        )}
        {save && (
          <Button
            variant="ghost"
            style={o.other}
            onPress={() => {
              void save().catch(fail);
            }}
          >
            {t('save')}
          </Button>
        )}
        {busy && (
          <Text role="status" style={o.text}>
            {t('pressToConfirm')}
          </Text>
        )}
        {problem !== '' && <Text style={o.text}>{problem}</Text>}
      </View>
    </ScrollView>
  );
}
