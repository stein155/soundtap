// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Accordion } from '../../../molecules/Accordion';
import { SetSwitch } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { Slider } from '../../../atoms/Slider';
import { Card, Head, Inset, Level, Name, Scale } from '../SoundSettings/parts';
import { useTrailingSend } from '../SoundSettings/useTrailingSend';
import { useI18n } from '../../../../lib/i18n';
import type { Commit, Open, Page } from './groups';

// The level a maximum volume starts at when it is switched on.
const MAX_VOLUME_START = 60;
// How long the maximum's slider rests before its level goes to the speaker.
const MAX_VOLUME_SEND_MS = 400;

// The Maximum volume row (ADR 0156): its page has the switch and, while on, the level.
export function MaxVolumeRow({
  page,
  commit,
  open,
}: {
  readonly page: Page;
  readonly commit: Commit;
  readonly open: ReturnType<Open>;
}): ReactElement {
  const { t } = useI18n();
  const later = useTrailingSend(MAX_VOLUME_SEND_MS);
  const level = page.form?.maxVolume ?? 0;
  const on = level > 0;
  const shown = String(level);
  // The switch goes the way the slider does, so a level the slider still holds back does not
  // land after it and switch the maximum on again.
  const send = (n: number) => {
    page.set('maxVolume', n);
    later(() => commit('maxVolume', n));
  };
  return (
    <Accordion {...open} icon="volume" title={t('maxVolume')} summary={on ? shown : t('off')}>
      <SetMenu note={t('maxVolumeHint')}>
        <SetSwitch
          label={t('maxVolume')}
          on={on}
          onToggle={() => send(on ? 0 : MAX_VOLUME_START)}
        />
        {on && (
          <Card>
            <Head>
              <Name>{t('volume')}</Name>
              <Level>{shown}</Level>
            </Head>
            <Inset>
              <Slider
                tall
                value={level}
                onChange={send}
                label={t('maxVolume')}
                min={1}
                max={100}
                valueText={shown}
              />
            </Inset>
            <Scale low="1" high="100" />
          </Card>
        )}
      </SetMenu>
    </Accordion>
  );
}
