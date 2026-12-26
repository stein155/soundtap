// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, type ReactNode, type ReactElement } from 'react';
import { useI18n } from '../../../../lib/i18n';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Note } from '../../../atoms/Note';
import { SubmitContext } from '../../../../ui/submit';
import { Dock, Form, Submit } from './parts';
import { canJoin, type JoinTarget, type WifiJoin } from './useWifiJoin';

// The form around a network to join: Connect, and only once for what it holds. docked:
// Connect (and after) at the bottom of the screen, with how the join goes (status) above
// it (the first-run page).
export function JoinForm({
  join,
  target,
  children,
  after,
  docked = false,
  status,
}: {
  readonly join: WifiJoin;
  readonly target: JoinTarget;
  readonly children: ReactNode;
  readonly after?: ReactNode;
  readonly docked?: boolean | undefined;
  readonly status?: ReactNode;
}): ReactElement {
  const { t } = useI18n();
  const { kind } = join.phase;
  const locked = !canJoin(target) || kind === 'busy' || kind === 'done';
  const send = useCallback((): void => {
    if (!locked) void join.connect(target);
  }, [locked, join, target]);
  const submit = (
    <Button variant="stockholm" wide submit disabled={locked} onPress={send}>
      {t('wifiConnect')}
    </Button>
  );
  return (
    <Form docked={docked}>
      <SubmitContext.Provider value={send}>{children}</SubmitContext.Provider>
      {status}
      {docked ? (
        <Dock>
          {submit}
          {after}
        </Dock>
      ) : (
        <>
          <Submit>{submit}</Submit>
          {after}
        </>
      )}
    </Form>
  );
}

// How the join goes, and on the first-run page where to find the speaker once it is done:
// soundtap.local, never a speaker's own .local name (ADR 0043), or the router's list of
// devices, which lists the speaker by the Latin letters and digits of device, its name. A name
// with none is listed by the speaker's own name, which is not for people: no hint then
// (dhcpHostname in identity.go).
export function JoinStatus({
  join,
  fixedSurvey = false,
  device,
}: {
  readonly join: WifiJoin;
  readonly fixedSurvey?: boolean | undefined;
  readonly device?: string | undefined;
}): ReactElement {
  const { t } = useI18n();
  const { kind, text } = join.phase;
  return (
    <>
      {text !== '' && (
        <Hint error={kind === 'error'} role="status">
          {text}
        </Hint>
      )}
      {kind === 'busy' && <Hint>{t('wifiPleaseWait')}</Hint>}
      {kind === 'done' && fixedSurvey && (
        <>
          <Note>{t('setupNextSteps', { host: 'soundtap.local' })}</Note>
          {device !== undefined && /[a-z0-9]/iu.test(device.normalize('NFKD')) && (
            <Note>{t('setupRouterHint', { device })}</Note>
          )}
        </>
      )}
    </>
  );
}
