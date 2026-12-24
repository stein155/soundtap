// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text } from 'react-native';
import { openTrial, useTrial, useTrials } from '../../../hooks/trials';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { Button } from '../../atoms/Button';
import { Hint } from '../../atoms/Hint';
import { Icon } from '../../atoms/Icon';
import { NoticeCard } from '../../molecules/NoticeCard';
import { look } from '../settings/UpdateSettings/look';

// The question of an untested model (ADR 0144), as a small notice over the dock until it is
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
    <Tap onPress={() => openTrial(speakerArg(room))} style={look.pill}>
      <Icon.info
        width={14}
        height={14}
        aria-hidden="true"
        style={{ display: 'block', flexShrink: 0, color: color.onInk }}
      />
      <Text style={look.pillText}>{`${room.name} · ${t('trialTitle')}`}</Text>
    </Tap>
  );
}

// The same on the speaker's own pages, at the top. On the Updates page it says that updates wait
// for the answer.
export function TrialCard({
  speaker,
  updates = false,
}: {
  readonly speaker: string;
  readonly updates?: boolean;
}): ReactElement | null {
  const { t } = useI18n();
  if (useTrial(speaker) === null) return null;
  return (
    <NoticeCard label={t('trialTitle')}>
      <Hint role="status">{t(updates ? 'trialUpdates' : 'trialWaiting')}</Hint>
      <Button variant="stockholm" onPress={() => openTrial(speaker)}>
        {t('trialCheck')}
      </Button>
    </NoticeCard>
  );
}
