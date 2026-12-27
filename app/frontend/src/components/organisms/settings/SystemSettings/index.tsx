// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { View } from 'react-native';
import { Flush } from '../../../../ui/flush';
import { asDiv, gutter } from '../../../../ui/tokens';
import { Icon } from '../../../atoms/Icon';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { ConfirmAction } from '../../../molecules/ConfirmAction';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { StatusCard } from '../../../molecules/StatusCard';
import { useI18n } from '../../../../lib/i18n';
import { useNotify } from '../../../../hooks/useNotify';
import { failureText } from '../../../../lib/failure';
import { saveBlob } from '../../../../lib/saveBlob';
import { factoryReset, getSupportBundle } from '../../../../lib/api';
import { Checks, type CheckPage } from '../Checks';

// The card's inside, with room around the button.
const pad = { ...asDiv, paddingVertical: 16, paddingHorizontal: gutter } as const;

// Downloads the support bundle: one zip for a bug report. A fetch rather than a link, so the
// page can say that the speaker waits for a press (ADR 0055) and say so when it was refused.
function useSupportDownload(speaker: string) {
  const { t } = useI18n();
  const notify = useNotify();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  // The zip waiting for a fresh press to reach the share sheet (saveBlob).
  const [save, setSave] = useState<(() => Promise<void>) | null>(null);
  // A failure is a passing message: the page's toast, as everywhere else.
  const fail = (e: unknown) => {
    const text = failureText(e, t('supportBundleFailed'), t);
    if (notify) notify(text);
    else setError(text);
  };
  const download = async () => {
    setBusy(true);
    setError('');
    setSave(null);
    try {
      const { blob, name } = await getSupportBundle(speaker);
      const later = await saveBlob(blob, name);
      if (later) setSave(() => later);
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };
  // Called straight from the press: the share sheet opens only within it.
  const saveNow =
    save &&
    (() => {
      void save().catch(fail);
    });
  return { busy, error, download, saveNow };
}

// The support bundle's own card.
function SupportBundle({
  busy,
  error,
  download,
  saveNow,
}: ReturnType<typeof useSupportDownload>): ReactElement {
  const { t } = useI18n();
  return (
    <SetMenu title={t('supportBundle')}>
      <View style={pad}>
        <Flush.Provider value>
          <Button
            variant="stockholm"
            wide
            onPress={() => {
              void download();
            }}
            disabled={busy}
            busy={busy}
          >
            <Icon.download width="18" height="18" />
            {t('supportDownload')}
          </Button>
          {saveNow && (
            <Button variant="stockholm" wide onPress={saveNow}>
              {t('save')}
            </Button>
          )}
          <Hint followed>{t('supportContents')}</Hint>
          <StatusCard icon={<Icon.press width="22" height="22" />}>{t('supportPress')}</StatusCard>
          {error !== '' && (
            <Hint error role="alert">
              {error}
            </Hint>
          )}
        </Flush.Provider>
      </View>
    </SetMenu>
  );
}

// Help: what is wrong with the speaker (ADR 0157), then the support bundle, one zip of logs
// for a bug report.
export function SupportSettings({
  speaker,
  onOpen,
}: {
  readonly speaker: string;
  readonly onOpen: (page: CheckPage) => void;
}): ReactElement {
  const support = useSupportDownload(speaker);
  return (
    <>
      <Checks
        speaker={speaker}
        onOpen={onOpen}
        onSupport={() => {
          void support.download();
        }}
        supportBusy={support.busy}
      />
      <SupportBundle {...support} />
    </>
  );
}

// Factory reset: presets, settings, name, pairings and Wi-Fi go, never the firmware; the
// speaker restarts into setup mode. Its own red row, apart from everything else.
export function FactoryReset({ speaker }: { readonly speaker: string }): ReactElement {
  const { t } = useI18n();
  const [result, setResult] = useState<{ text: string; error: boolean } | null>(null);
  const reset = async () => {
    try {
      await factoryReset(speaker);
      // Says what comes next: the speaker restarts into setup mode.
      setResult({ text: t('resetNextSteps'), error: false });
    } catch (e) {
      setResult({ text: failureText(e, t('resetFailed'), t), error: true });
    }
  };
  return (
    <>
      <SetMenu apart>
        <ConfirmAction
          destructive
          label={t('eraseAllBtn')}
          title={t('factoryResetAsk')}
          warning={t('factoryResetHint')}
          confirmLabel={t('eraseAllBtn')}
          onConfirm={reset}
          trigger={(ask) => <SetItem danger icon="trash" label={t('eraseAllBtn')} onPress={ask} />}
        />
      </SetMenu>
      {result && (
        <Hint error={result.error} role="status">
          {result.text}
        </Hint>
      )}
    </>
  );
}
