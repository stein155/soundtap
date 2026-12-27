// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { View } from 'react-native';
import { Flush } from '../../../../ui/flush';
import { asDiv, color, gutter } from '../../../../ui/tokens';
import { Icon } from '../../../atoms/Icon';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { SaveLater } from '../../../molecules/SaveLater';
import { SetMenu } from '../../../molecules/SetMenu';
import { StatusCard } from '../../../molecules/StatusCard';
import { useI18n, type I18nKey } from '../../../../lib/i18n';
import { failureText } from '../../../../lib/failure';
import { getChecks, reboot } from '../../../../lib/api';
import type { Check } from '../../../../lib/types';
import type { Later } from '../../../../lib/saveBlob';

// The card's inside, with room around the cards and their buttons.
const pad = { ...asDiv, gap: 10, paddingVertical: 16, paddingHorizontal: gutter } as const;

// One check: its card, and its button under it.
const line = { ...asDiv, gap: 8 } as const;

// What each check says when it does not pass, and what to do about it.
const SAYS: Record<Check['id'], readonly [I18nKey, I18nKey]> = {
  wifi: ['check_wifi', 'checkDo_wifi'],
  clock: ['check_clock', 'checkDo_clock'],
  update: ['check_update', 'checkDo_update'],
  storage: ['check_storage', 'checkDo_report'],
  space: ['check_space', 'checkDo_report'],
  memory: ['check_memory', 'checkDo_memory'],
  amp: ['check_amp', 'checkDo_amp'],
  battery: ['check_battery', 'checkDo_report'],
  'battery-low': ['check_batteryLow', 'checkDo_batteryLow'],
  restarts: ['check_restarts', 'checkDo_report'],
  spotify: ['check_spotify', 'checkDo_stopped'],
  airplay: ['check_airplay', 'checkDo_stopped'],
  multiroom: ['check_multiroom', 'checkDo_stopped'],
  service: ['check_service', 'checkDo_stopped'],
  fault: ['check_fault', 'checkDo_report'],
};

// The settings pages a check's button opens.
export type CheckPage = 'wifi' | 'updates';

interface Props {
  readonly speaker: string;
  // Opens one of the speaker's settings pages.
  readonly onOpen: (page: CheckPage) => void;
  // Downloads the support bundle, as its own button does, and whether that is under way.
  readonly onSupport: () => void;
  readonly supportBusy?: boolean;
  // The bundle waiting for the owner's press on Save (saveBlob), here too, beside the button
  // that started it, and what a failed save says.
  readonly supportLater?: Later | null;
  readonly onSupportFail?: (e: unknown) => void;
}

const ignore = (): void => undefined;

// The button beside a check, for the action it suggests.
function ActionButton({
  action,
  speaker,
  onOpen,
  onSupport,
  supportBusy = false,
  supportLater = null,
  onSupportFail = ignore,
}: Props & {
  // A string, not the spec's list: a newer speaker can send an action this app does not know.
  readonly action: string;
}): ReactElement | null {
  const { t } = useI18n();
  const [restart, setRestart] = useState<{ busy: boolean; text: string; error: boolean }>({
    busy: false,
    text: '',
    error: false,
  });
  const press = async () => {
    setRestart({ busy: true, text: '', error: false });
    try {
      // The speaker waits for a press on itself first (ADR 0055).
      await reboot(speaker);
      setRestart({ busy: false, text: t('firmwareRebooting'), error: false });
    } catch (e) {
      setRestart({ busy: false, text: failureText(e, t('checkRestartFailed'), t), error: true });
    }
  };
  if (action === 'wifi')
    return (
      <Button variant="ghost" wide onPress={() => onOpen('wifi')}>
        {t('checkOpenWifi')}
      </Button>
    );
  if (action === 'update')
    return (
      <Button variant="ghost" wide onPress={() => onOpen('updates')}>
        {t('checkOpenUpdates')}
      </Button>
    );
  if (action === 'support')
    return (
      <>
        <Button variant="ghost" wide busy={supportBusy} disabled={supportBusy} onPress={onSupport}>
          {t('supportDownload')}
        </Button>
        {supportLater && (
          <SaveLater
            later={supportLater}
            label={t('save')}
            onFail={onSupportFail}
            variant="ghost"
            wide
          />
        )}
      </>
    );
  // An action this app does not know yet, from a newer speaker, has no button.
  if (action !== 'restart') return null;
  return (
    <>
      <Button
        variant="ghost"
        wide
        busy={restart.busy}
        disabled={restart.busy}
        onPress={() => {
          void press();
        }}
      >
        {t('checkRestart')}
      </Button>
      {restart.text !== '' && (
        <Hint error={restart.error} role={restart.error ? 'alert' : 'status'}>
          {restart.text}
        </Hint>
      )}
    </>
  );
}

// What is wrong with the speaker, in plain words, each with what to do and a button where
// there is one (ADR 0157). Read once as the page opens; it changes nothing by itself.
export function Checks(props: Props): ReactElement {
  const { speaker } = props;
  const { t } = useI18n();
  // undefined while the speaker is asked, null when it did not answer.
  const [checks, setChecks] = useState<Check[] | null | undefined>(undefined);
  useEffect(() => {
    let live = true;
    void getChecks(speaker).then((list) => {
      if (live) setChecks(list);
    });
    return () => {
      live = false;
    };
  }, [speaker]);
  // A status this app does not know yet, from a newer speaker, is left out. So is an id it
  // cannot word, but never in silence: it then says the speaker found a fault, with the
  // support bundle, unless it says that already.
  const failing = checks?.filter((c) => c.status === 'warn' || c.status === 'fail') ?? [];
  const wrong = failing.filter((c) => Object.hasOwn(SAYS, c.id));
  const unknown = failing.filter((c) => !Object.hasOwn(SAYS, c.id));
  if (unknown.length > 0 && !wrong.some((c) => c.id === 'fault')) {
    const status = unknown.some((c) => c.status === 'fail') ? 'fail' : 'warn';
    wrong.push({ id: 'fault', status, action: 'support' });
    // The failing first, as the speaker sends them.
    wrong.sort((a, b) => Number(b.status === 'fail') - Number(a.status === 'fail'));
  }
  return (
    <SetMenu title={t('checksTitle')}>
      <View style={pad}>
        <Flush.Provider value>
          {checks === undefined && <StatusCard busy>{t('checksBusy')}</StatusCard>}
          {checks === null && <Hint role="status">{t('checksFailed')}</Hint>}
          {checks && wrong.length === 0 && (
            <StatusCard icon={<Icon.check width="22" height="22" />}>
              {t('checksAllGood')}
            </StatusCard>
          )}
          {wrong.map((c) => {
            const [says, todo] = SAYS[c.id];
            return (
              <View
                key={c.id}
                role="group"
                // A fault or a warning in words too, as the icon and its colour say it.
                aria-label={t(c.status === 'fail' ? 'checkFail' : 'checkWarn', { what: t(says) })}
                style={line}
              >
                <StatusCard
                  icon={
                    // A fail in red and in its own shape: red alone is lost on some eyes.
                    c.status === 'fail' ? (
                      <Icon.warning width="22" height="22" style={{ color: color.danger }} />
                    ) : (
                      <Icon.info width="22" height="22" />
                    )
                  }
                >
                  {`${t(says)} ${t(todo)}`}
                </StatusCard>
                {c.action && <ActionButton {...props} action={c.action} />}
              </View>
            );
          })}
        </Flush.Provider>
      </View>
    </SetMenu>
  );
}
