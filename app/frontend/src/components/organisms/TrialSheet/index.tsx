// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement, type ReactNode } from 'react';
import { View } from 'react-native';
import { closeTrial, useShownTrial, useTrial, type Waiting } from '../../../hooks/trials';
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

// The question itself: a sound to judge by, how long it waits, and the two answers. A speaker
// that cannot go back says so, and has only the one.
function Question({
  name,
  endsAt,
  answer,
  press,
  onBack,
}: {
  readonly name: string;
  readonly endsAt: number | null;
  readonly answer: Answer;
  // The request for a key, while going back waits for one.
  readonly press: ReactNode;
  readonly onBack: () => void;
}): ReactElement {
  const { t, lang } = useI18n();
  // Redrawn as the time runs.
  useMinutesLeft(endsAt);
  const when = endsAt === null ? null : timeLeft(endsAt, lang);
  const { busy, failure } = answer;
  return (
    <>
      <Note intro>{t('trialIntro', { name })}</Note>
      <Note>
        {when === null ? t('trialNoWayBack', { name }) : t('trialDeadline', { name, when })}
      </Note>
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
      {failure?.alone === true && when !== null && (
        <Hint>{t('trialBackAlone', { name, when })}</Hint>
      )}
      {press}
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
        {when !== null && (
          <Button
            variant="ghost"
            wide
            disabled={busy !== null}
            busy={busy === 'back'}
            onPress={onBack}
          >
            {t('trialFails')}
          </Button>
        )}
      </View>
    </>
  );
}

interface Asked {
  readonly speaker: string;
  readonly left: string | undefined;
  readonly waiting: Waiting | null;
}

// What the sheet shows, and whether it is open. Closed, it keeps what it showed: an answer takes
// the question away, and the sheet would leave empty.
function useView(): Asked & { readonly open: boolean } {
  const shown = useShownTrial();
  const speaker = shown?.speaker ?? '';
  const left = shown?.left;
  const waiting = useTrial(speaker);
  const open = shown !== null && (left !== undefined || waiting !== null);
  const [last, setLast] = useState<Asked>({ speaker, left, waiting });
  if (open && (last.speaker !== speaker || last.left !== left || last.waiting !== waiting))
    setLast({ speaker, left, waiting });
  return open ? { open, speaker, left, waiting } : { ...last, open };
}

// An untested model asks its owner whether SoundTap works on it (ADR 0146). It opens by itself
// after the install and from the notices (notice.tsx), over any page, for the speaker the page
// controls or any other. Once the speaker goes back it says what happens now.
export function TrialSheet({
  rooms,
  notify,
  press,
  onOther,
}: {
  readonly rooms: readonly Room[];
  readonly notify: Notify;
  // PressHere of the speaker on show, on both of its pages: the prompt keeps quiet for as long as
  // the sheet is open. Handed in, as the first page has it already: imported here it would cost
  // that page a script more.
  readonly press: ReactNode;
  // The speakers, to go on with another one.
  readonly onOther: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { open, speaker, left, waiting } = useView();
  const name = rooms.find((r) => speakerArg(r) === speaker)?.name || 'SoundTap';
  const answer = useAnswer(speaker, name, notify);
  // The speaker the owner is asked once more about. The question gone, closed or another
  // speaker's, that goes with it: opened again, the sheet starts at the question.
  const [asking, setAsking] = useState<string | null>(null);
  const sure = asking !== null && open && left === undefined && asking === speaker;
  if (asking !== null && !sure) setAsking(null);
  return (
    <>
      <SheetModal open={open} onClose={closeTrial} label={t('trialTitle')} frame="speakers">
        {(close) => (
          <>
            <SheetHead title={t('trialTitle')} onClose={close} />
            <SheetBody>
              {left !== undefined && (
                <>
                  {press}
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
              {left === undefined && waiting !== null && (
                <Question
                  name={name}
                  endsAt={waiting.endsAt}
                  answer={answer}
                  press={press}
                  onBack={() => setAsking(speaker)}
                />
              )}
            </SheetBody>
          </>
        )}
      </SheetModal>
      <ConfirmSheet
        open={sure}
        title={t('trialBackTitle')}
        body={t('trialBackBody', { name })}
        confirmLabel={t('trialBackConfirm')}
        onConfirm={() => {
          // Not while it closes: the sheet behind it may be another speaker's by then.
          if (sure) answer.back();
        }}
        onClose={() => setAsking(null)}
      />
    </>
  );
}
