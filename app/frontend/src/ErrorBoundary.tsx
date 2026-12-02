// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Component, useState, type ErrorInfo, type ReactElement, type ReactNode } from 'react';
import { getSupportBundle } from './lib/api/settings';
import { failureText } from './lib/failure';
import { saveBlob } from './lib/saveBlob';
import { DEFAULT_LANG, makeT, type TranslateFn } from './lib/i18n';

// The page's language as useLanguage last set it on <html lang>; English before that.
const pageLang = () => document.documentElement.lang || DEFAULT_LANG;

// The last line of defence: one bad payload used to blank the whole UI, the Wi-Fi setup
// page in AP mode included. Plain markup on purpose -- theme and the i18n context live
// inside what just failed -- but in the page's language: the messages it already loaded
// are read straight from lib/i18n, so the fallback needs nothing that may have broken.
// React's error boundary contract asks for a class; it re-renders with whatever it wraps.
// eslint-disable-next-line react/require-optimization -- a boundary must not skip its children's renders
export class ErrorBoundary extends Component<{ children: ReactNode }, { error?: Error }> {
  public override state: { error?: Error } = {};

  public static getDerivedStateFromError(error: Error): { error: Error } {
    return { error };
  }

  public override componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error(error, info.componentStack);
  }

  public override render(): ReactNode {
    const { error } = this.state;
    const { children } = this.props;
    if (!error) return children;
    const t = makeT(pageLang());
    return (
      <div role="alert" style={{ fontFamily: 'sans-serif', padding: 16, maxWidth: 480 }}>
        <h1 style={{ fontSize: 20 }}>{t('crashTitle')}</h1>
        <p>{t('crashHint')}</p>
        <p>
          <code>{error.message}</code>
        </p>
        <button type="button" onClick={() => window.location.reload()}>
          {t('reloadNow')}
        </button>{' '}
        <Diagnostics t={t} />
      </div>
    );
  }
}

function Diagnostics({ t }: { readonly t: TranslateFn }): ReactElement {
  const [downloading, setDownloading] = useState(false);
  const [errorText, setErrorText] = useState('');
  const download = async () => {
    setDownloading(true);
    setErrorText('');
    try {
      const { blob, name } = await getSupportBundle('');
      saveBlob(blob, name);
    } catch (error) {
      setErrorText(failureText(error, t('supportBundleFailed'), t));
    } finally {
      setDownloading(false);
    }
  };

  return (
    <>
      <button
        type="button"
        disabled={downloading}
        onClick={() => {
          void download();
        }}
      >
        {t('diagnostics')}
      </button>
      {downloading && <p role="status">{t('pressToConfirm')}</p>}
      {errorText && <p>{errorText}</p>}
    </>
  );
}
