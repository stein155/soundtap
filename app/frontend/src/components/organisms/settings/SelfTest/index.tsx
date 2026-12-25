// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { NoticeCard } from '../../../molecules/NoticeCard';
import { useI18n, type I18nKey } from '../../../../lib/i18n';
import { useSpeakerResource } from '../../../../hooks/speaker/resource';
import { ensureResource } from '../../../../hooks/speaker/store';
import { markSelfTestSeen } from '../../../../lib/api';
import type { SelfTestCheck } from '../../../../lib/types';

// What to tell the owner for each check that failed. An id this build does not know (a newer
// speaker) is left out; the headline still says not everything works.
const SAYS: Record<SelfTestCheck['id'], I18nKey> = {
  soundtapd: 'selfTest_soundtapd',
  audio: 'selfTest_audio',
  wifi: 'selfTest_wifi',
  spotify: 'selfTest_spotify',
  airplay: 'selfTest_airplay',
  bluetooth: 'selfTest_bluetooth',
  multiroom: 'selfTest_multiroom',
  clock: 'selfTest_clock',
  settings: 'selfTest_settings',
  group: 'selfTest_group',
};

// The speaker's check of itself after an update (ADR 0158), shown once: OK marks it seen on
// the speaker, so it does not come back on this or another phone.
export function SelfTestNotice({ speaker }: { readonly speaker: string }): ReactElement | null {
  const { t } = useI18n();
  // Read with the rest of the speaker page (useSpeakerSettings); shown on its own, it asks itself.
  const held = useSpeakerResource('selftest', speaker);
  useEffect(() => {
    void ensureResource('selftest', speaker);
  }, [speaker]);
  const [hidden, setHidden] = useState(false);
  const result = held?.result;
  if (hidden || !result || result.seen) return null;
  const failed = result.checks.filter((c) => c.status === 'fail' && c.id in SAYS);
  const headline = t(
    result.checks.some((c) => c.status === 'fail') ? 'selfTestFailed' : 'selfTestOk',
    { version: result.version }
  );
  return (
    <NoticeCard label={headline}>
      <Hint role="status">{headline}</Hint>
      {failed.map((c) => (
        <Hint key={c.id}>{t(SAYS[c.id])}</Hint>
      ))}
      <Button
        variant="stockholm"
        onPress={() => {
          setHidden(true);
          // On failure the speaker shows it again next time, which is the safe side.
          void markSelfTestSeen(speaker).catch(() => undefined);
        }}
      >
        {t('ok')}
      </Button>
    </NoticeCard>
  );
}
