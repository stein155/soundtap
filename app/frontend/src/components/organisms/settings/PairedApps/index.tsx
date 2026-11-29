// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useState, type ReactElement } from 'react';
import { Hint } from '../../../atoms/Hint';
import { TextButton } from '../../../atoms/TextButton';
import { SetMenu } from '../../../molecules/SetMenu';
import { useI18n } from '../../../../lib/i18n';
import { getPairedClients, unpairClient, type PairedClient } from '../../../../lib/api';
import { Forget, Name, Row } from '../BluetoothSettings/styled';

// The API clients the owner paired with a press (ADR 0055), each with its own Remove,
// which waits for a press too. There is no pair button: a client pairs itself.
export function PairedApps({ speaker }: { readonly speaker: string }): ReactElement | null {
  const { t } = useI18n();
  const [clients, setClients] = useState<PairedClient[] | null>(null);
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

  if (clients === null) return null;

  const remove = async (client: PairedClient) => {
    setError('');
    try {
      await unpairClient(client.id, speaker);
    } catch {
      setError(t('pairedAppsRemoveFailed', { name: client.name }));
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
                onClick={() => {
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
      {error && (
        <Hint error role="status">
          {error}
        </Hint>
      )}
    </SetMenu>
  );
}
