// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { openTrial, useTrial, useTrials } from '../../../hooks/trials';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import { useI18n } from '../../../lib/i18n';
import { Button } from '../../atoms/Button';
import { Hint } from '../../atoms/Hint';
import { DockNotice } from '../../molecules/DockNotice';
import { NoticeCard } from '../../molecules/NoticeCard';

// The question of an untested model (ADR 0145), as a small notice over the dock until it is
// answered; a tap opens it. The speaker the page controls goes first.
export function TrialNotice({
  rooms,
  lead,
}: {
  readonly rooms: readonly Room[];
  readonly lead: Room;
}): ReactElement | null {
  const { t } = useI18n();
  const trials = useTrials();
  const room = [lead, ...rooms].find((r) => trials.has(speakerArg(r)));
  if (!room) return null;
  return (
    <DockNotice icon="info" onPress={() => openTrial(speakerArg(room))}>
      {`${room.name} · ${t('trialTitle')}`}
    </DockNotice>
  );
}

// The same on the speaker's own pages, at the top. On the Updates page it says that updates wait
// for the answer, as does a speaker that cannot go back: SoundTap stays there anyway.
export function TrialCard({
  speaker,
  updates = false,
}: {
  readonly speaker: string;
  readonly updates?: boolean;
}): ReactElement | null {
  const { t } = useI18n();
  const waiting = useTrial(speaker);
  if (waiting === null) return null;
  const stays = waiting.endsAt === null;
  return (
    <NoticeCard label={t('trialTitle')}>
      <Hint role="status">{t(updates || stays ? 'trialUpdates' : 'trialWaiting')}</Hint>
      <Button variant="stockholm" onPress={() => openTrial(speaker)}>
        {t('trialCheck')}
      </Button>
    </NoticeCard>
  );
}
