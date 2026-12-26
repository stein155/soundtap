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

// What to tell the owner for each check that failed, and what to do. The ids shared with what
// is wrong (ADR 0157) say it in its words; the rest are the self-test's own. An id this build
// does not know (a newer speaker) is left out; the headline still says not everything works.
const SAYS: Record<SelfTestCheck['id'], readonly I18nKey[]> = {
  restarts: ['check_restarts', 'checkDo_report'],
  amp: ['check_amp', 'checkDo_amp'],
  audio: ['selfTest_audio'],
  network: ['selfTest_network'],
  spotify: ['check_spotify', 'checkDo_stopped'],
  airplay: ['check_airplay', 'checkDo_stopped'],
  bluetooth: ['selfTest_bluetooth'],
  multiroom: ['check_multiroom', 'checkDo_stopped'],
  clock: ['check_clock', 'checkDo_clock'],
  settings: ['selfTest_settings', 'checkDo_report'],
  group: ['selfTest_group'],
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
  const failed = result.checks.filter((c) => c.status === 'fail' && Object.hasOwn(SAYS, c.id));
  const headline = t(
    result.checks.some((c) => c.status === 'fail') ? 'selfTestFailed' : 'selfTestOk',
    { version: result.version }
  );
  return (
    <NoticeCard label={headline}>
      <Hint role="status">{headline}</Hint>
      {failed.map((c) => (
        <Hint key={c.id}>{SAYS[c.id].map((key) => t(key)).join(' ')}</Hint>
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
