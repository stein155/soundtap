// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState } from 'react';
import { failureText } from '../../../../lib/failure';
import { useI18n } from '../../../../lib/i18n';

// Runs a change on the speaker: busy while it is on its way, and why it was refused.
export function useRun(): {
  busy: boolean;
  error: string;
  run: (change: () => Promise<void>, then?: () => void) => void;
} {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const go = async (change: () => Promise<void>, then?: () => void) => {
    setBusy(true);
    setError('');
    try {
      await change();
      then?.();
    } catch (e) {
      setError(failureText(e, t('saveFailed'), t));
    } finally {
      setBusy(false);
    }
  };
  return {
    busy,
    error,
    run: (change, then) => {
      void go(change, then);
    },
  };
}
