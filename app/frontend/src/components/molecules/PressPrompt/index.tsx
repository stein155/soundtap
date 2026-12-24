// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type ReactElement } from 'react';
import { StyleSheet, Text } from 'react-native';
import { getVersion } from '../../../lib/api';
import { settlePress, showPress, type PressWait } from '../../../lib/base';
import { useI18n } from '../../../lib/i18n';
import { Bubble } from '../Toast';
import { TopLayer } from '../TopLayer';
import { useAsking, usePressHere, useWaits } from './press';
import { color, inheritFont, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  text: {
    ...inheritFont,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    fontSize: 13.5,
    ...weight(600),
    color: color.onInk,
  },
});

// How often the speaker is asked whether it has seen the press.
const PRESS_POLL_MS = 1000;

// While a request waits for a key held on the speaker, say so, and then how it ended.
export function PressPrompt(): ReactElement | null {
  const waits = useWaits();
  // The newest wait shows. A pending Wi-Fi join shows nothing until the speaker waits for it:
  // the newest wait before it shows meanwhile, and both keep asking the speaker.
  const wait = waits.at(-1);
  const shown = [...waits].reverse().find((w) => w.phase !== 'pending');
  if (!wait) return null;
  return (
    <>
      {wait !== shown && <Prompt key={wait.id} wait={wait} />}
      {shown && <Prompt key={shown.id} wait={shown} />}
    </>
  );
}

// The request answers only when its work is done, an install minutes after the press, so
// the speaker is asked meanwhile. Only a state that follows "waiting" is this request's:
// what an earlier one left behind says nothing. A pending request, a Wi-Fi join, shows once
// the speaker says a Wi-Fi join waits: another client's request waiting then is not this
// one's, and a hold for it would confirm theirs. A speaker that does not name the waiting
// request (confirmAction) has no join without the hold: its wait is this one's.
function usePressState({ id, speaker, phase }: PressWait): void {
  const seen = useRef(false);
  useEffect(() => {
    if (phase !== 'waiting' && phase !== 'pending') return undefined;
    const timer = setInterval(() => {
      void getVersion(speaker).then((v) => {
        if (v?.confirm === 'waiting') {
          const other = v.confirmAction !== undefined && v.confirmAction !== 'POST /api/wifi';
          if (phase === 'pending' && other) return;
          seen.current = true;
          showPress(id);
        } else if (seen.current && v?.confirm) settlePress(id, v.confirm);
      });
    }, PRESS_POLL_MS);
    return () => clearInterval(timer);
  }, [id, speaker, phase]);
}

function Prompt({ wait }: { readonly wait: PressWait }): ReactElement | null {
  const { t } = useI18n();
  const { speaker, phase } = wait;
  const asking = useAsking(speaker);
  const inSheet = usePressHere() === speaker;
  usePressState(wait);
  const key = { waiting: asking, confirmed: 'pressConfirmed', expired: 'pressExpired' } as const;
  if (phase === 'pending' || inSheet) return null;
  return (
    // Above the sheets on the web and on iOS. On Android it lies under them (ui/Above.native.tsx),
    // so a sheet that stays open while it waits asks itself (PressHere). Pinned to the window, as
    // it has to show on the setup page too.
    <TopLayer>
      <Bubble role="status" pinned>
        <Text style={s.text}>{t(key[phase])}</Text>
      </Bubble>
    </TopLayer>
  );
}
