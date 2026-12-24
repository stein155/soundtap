// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { View } from 'react-native';
import { closeTrial, useShownTrial, useTrial } from '../../../hooks/trials';
import type { Notify } from '../../../hooks/useErrorReporter';
import { useMinutesLeft } from '../../../hooks/useMinutesLeft';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import { useI18n } from '../../../lib/i18n';
import { timeLeft } from '../../../lib/recent';
import { Button } from '../../atoms/Button';
import { Hint } from '../../atoms/Hint';
import { Note } from '../../atoms/Note';
import { ConfirmSheet } from '../../molecules/ConfirmSheet';
import { SetItem } from '../../molecules/SetItem';
import { SetMenu } from '../../molecules/SetMenu';
import { SheetHead } from '../../molecules/SheetHead';
import { SheetModal } from '../../molecules/SheetModal';
import { sp } from '../SpeakersSheet/look';
import { SheetBody } from '../SpeakersSheet/parts';
import { useAnswer, type Answer } from './useAnswer';

// The question itself: a sound to judge by, how long it waits, and the two answers.
function Question({
  name,
  endsAt,
  answer,
  onBack,
}: {
  readonly name: string;
  readonly endsAt: number;
  readonly answer: Answer;
  readonly onBack: () => void;
}): ReactElement {
  const { t, lang } = useI18n();
  // Redrawn as the time runs.
  useMinutesLeft(endsAt);
  const when = timeLeft(endsAt, lang);
  const { busy, failure } = answer;
  return (
    <>
      <Note intro>{t('trialIntro', { name })}</Note>
      <Note>{t('trialDeadline', { name, when })}</Note>
      <SetMenu>
        <SetItem
          acts
          icon="volume"
          label={t('trialSound')}
          disabled={busy !== null}
          onPress={answer.sound}
        />
      </SetMenu>
      {failure && (
        <Hint error role="alert">
          {failure.text}
        </Hint>
      )}
      {/* Nobody has tested this model's keys: the way back without them. */}
      {failure?.unpressed === true && <Hint>{t('trialBackAlone', { name, when })}</Hint>}
      <View style={sp.actions}>
        <Button
          variant="stockholm"
          wide
          disabled={busy !== null}
          busy={busy === 'works'}
          onPress={answer.works}
        >
          {t('trialWorks')}
        </Button>
        <Button
          variant="ghost"
          wide
          disabled={busy !== null}
          busy={busy === 'back'}
          onPress={onBack}
        >
          {t('trialFails')}
        </Button>
      </View>
    </>
  );
}

interface Asked {
  readonly speaker: string;
  readonly left: string | undefined;
  readonly endsAt: number | null;
}

// What the sheet shows, and whether it is open. Closed, it keeps what it showed: an answer takes
// the question away, and the sheet would leave empty.
function useView(): Asked & { readonly open: boolean } {
  const shown = useShownTrial();
  const speaker = shown?.speaker ?? '';
  const left = shown?.left;
  const endsAt = useTrial(speaker);
  const open = shown !== null && (left !== undefined || endsAt !== null);
  const [last, setLast] = useState<Asked>({ speaker, left, endsAt });
  if (open && (last.speaker !== speaker || last.left !== left || last.endsAt !== endsAt))
    setLast({ speaker, left, endsAt });
  return open ? { open, speaker, left, endsAt } : { ...last, open };
}

// An untested model asks its owner whether SoundTap works on it (ADR 0145). It opens by itself
// after the install and from the notices (notice.tsx), over any page, for the speaker the page
// controls or any other. Once the speaker goes back it says what happens now.
export function TrialSheet({
  rooms,
  notify,
  onOther,
}: {
  readonly rooms: readonly Room[];
  readonly notify: Notify;
  // The speakers, to go on with another one.
  readonly onOther: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { open, speaker, left, endsAt } = useView();
  const name = rooms.find((r) => speakerArg(r) === speaker)?.name || 'SoundTap';
  const answer = useAnswer(speaker, name, notify);
  const [asking, setAsking] = useState(false);
  return (
    <>
      <SheetModal open={open} onClose={closeTrial} label={t('trialTitle')} frame="speakers">
        {(close) => (
          <>
            <SheetHead title={t('trialTitle')} onClose={close} />
            <SheetBody>
              {left !== undefined && (
                <>
                  <Note intro>{t('trialLeaving', { name: left })}</Note>
                  <View style={sp.actions}>
                    <Button
                      variant="stockholm"
                      wide
                      onPress={() => {
                        close();
                        onOther();
                      }}
                    >
                      {t('offlineOther')}
                    </Button>
                  </View>
                </>
              )}
              {left === undefined && endsAt !== null && (
                <Question
                  name={name}
                  endsAt={endsAt}
                  answer={answer}
                  onBack={() => setAsking(true)}
                />
              )}
            </SheetBody>
          </>
        )}
      </SheetModal>
      <ConfirmSheet
        open={asking && open}
        title={t('trialBackTitle')}
        body={t('trialBackBody')}
        confirmLabel={t('trialBackConfirm')}
        onConfirm={answer.back}
        onClose={() => setAsking(false)}
      />
    </>
  );
}
