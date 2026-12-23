// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useState, type ReactElement } from 'react';
import { Hint } from '../../../atoms/Hint';
import { TextButton } from '../../../atoms/TextButton';
import { SetMenu } from '../../../molecules/SetMenu';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { useI18n } from '../../../../lib/i18n';
import { failureText } from '../../../../lib/failure';
import { getPairedClients, unpairClient, type PairedClient } from '../../../../lib/api';
import { Forget, Name, Row } from '../BluetoothSettings/parts';

const ONE_ROW: readonly number[] = [1];

// The API clients the owner paired with a press (ADR 0055), each with its own Remove,
// which waits for a press too. There is no pair button: a client pairs itself.
export function PairedApps({ speaker }: { readonly speaker: string }): ReactElement | null {
  const { t } = useI18n();
  // undefined until the speaker has answered; null on one without the list.
  const [clients, setClients] = useState<PairedClient[] | null | undefined>(undefined);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    // A speaker on an older release has no such list: the section stays away.
    const list = await getPairedClients(speaker).catch(() => null);
    setClients(list);
  }, [speaker]);
  useEffect(() => {
    let live = true;
    getPairedClients(speaker)
      .then((list) => {
        if (live) setClients(list);
      })
      .catch(() => {
        if (live) setClients(null);
      });
    return () => {
      live = false;
    };
  }, [speaker]);

  // The group came in under the page a moment after it opened.
  if (clients === undefined) return <SettingsLoading groups={ONE_ROW} />;
  if (clients === null) return null;

  const remove = async (client: PairedClient) => {
    setError('');
    try {
      await unpairClient(client.id, speaker);
    } catch (e) {
      setError(failureText(e, t('pairedAppsRemoveFailed', { name: client.name }), t));
    }
    await load();
  };

  return (
    <SetMenu title={t('pairedApps')}>
      {clients.length > 0 ? (
        clients.map((c) => (
          <Row key={c.id}>
            <Name>{c.name}</Name>
            <Forget>
              <TextButton
                onPress={() => {
                  void remove(c);
                }}
              >
                {t('remove')}
              </TextButton>
            </Forget>
          </Row>
        ))
      ) : (
        <Row>
          <Name>{t('pairedAppsNone')}</Name>
        </Row>
      )}
      {error !== '' && (
        <Hint error role="status">
          {error}
        </Hint>
      )}
    </SetMenu>
  );
}
