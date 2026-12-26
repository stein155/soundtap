// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { useCoreUpdate } from '../../../../hooks/useCoreUpdate';
import { useTrial } from '../../../../hooks/trials';
import { useReleases } from '../../../../hooks/useReleases';
import { useI18n } from '../../../../lib/i18n';
import { shortVersionLabel } from '../../../../lib/version';
import type { ReleaseRef, VersionInfo } from '../../../../lib/types';
import { VersionCard } from './VersionCard';
import { useUpdateConfirm } from './UpdateConfirm';

// The newest SoundTap when it is newer than the speaker's, else null; enabled only
// where the speaker updates its own firmware. null as a whole while nothing is known yet:
// no page read the release list of the version it runs, and the answer is on its way.
interface CoreLatest {
  ref: ReleaseRef | null;
  failed: boolean;
  clockNotSet: boolean;
}

export function useCoreLatest(
  speaker: string,
  enabled = true,
  check = 0,
  version: VersionInfo | null = null
): CoreLatest | null {
  const releases = useReleases(speaker, version, enabled, check);
  if (releases === undefined) return null;
  return {
    ref: releases?.core?.latest ?? null,
    failed: !releases || !!releases.unavailable,
    clockNotSet: releases?.unavailableCode === 'clock_not_set',
  };
}

// A newer SoundTap than the speaker runs, in the card drawn for a new version. Update
// asks once, as stock does, and then the speaker downloads it itself into its spare slot, without a press (a
// signed release it fetches, ADR 0048), restarts into it on its own, and the update screen
// (UpdateScreen) follows it away and back. The parent keys it by speaker, so a switch
// starts it afresh.
export function CoreUpdate({
  speaker,
  latest,
  version,
}: {
  readonly speaker: string;
  readonly latest: ReleaseRef;
  readonly version: VersionInfo | null;
}): ReactElement {
  const { t } = useI18n();
  const number = latest.tag.replace(/^(?:os-)?v/u, '');
  const update = useCoreUpdate(speaker, number, version?.os);
  const confirm = useUpdateConfirm(() => {
    void update.install();
  });
  const now = shortVersionLabel(version);
  // The speaker takes no update before its owner said that SoundTap works on it (ADR 0146):
  // the card above asks.
  const waits = useTrial(speaker) !== null;
  const following = update.phase === 'busy' || update.phase === 'updated';

  return (
    <>
      <VersionCard
        offer
        kicker={t('updatesNewVersion')}
        title={`SoundTap ${number}`}
        meta={[now && t('updatesNow', { version: now }), t('updatesSigned')]
          .filter(Boolean)
          .join(' · ')}
        notes={latest.notes}
      >
        {/* A finished update says Done on its screen and nothing here. */}
        {update.text !== '' && update.phase !== 'updated' && !waits && (
          <Hint
            error={update.phase === 'error'}
            role={update.phase === 'error' ? 'alert' : 'status'}
          >
            {update.text}
          </Hint>
        )}
        {update.phase !== 'done' && !waits && (
          <Button variant="stockholm" wide disabled={following} onPress={confirm.ask}>
            {t('updateInstall')}
          </Button>
        )}
      </VersionCard>
      {confirm.sheet}
    </>
  );
}
