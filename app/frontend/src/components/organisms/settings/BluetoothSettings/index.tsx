// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useState, type ReactElement } from 'react';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Frame } from '../../../molecules/SaveBar';
import { SetMenu } from '../../../molecules/SetMenu';
import { useI18n } from '../../../../lib/i18n';
import { failureText } from '../../../../lib/failure';
import {
  forgetBluetoothDevice,
  pairBluetooth,
  type BluetoothDevice,
  type BluetoothStatus,
} from '../../../../lib/api';
import { usePageVisible } from '../../../../hooks/usePageVisible';
import { useSpeakerResource } from '../../../../hooks/speaker/resource';
import { discardResource, refreshResource } from '../../../../hooks/speaker/store';
import { PairedDevices } from './Devices';
import { PAIR_WINDOW_MS, PairBlock, rememberWindow, windowOf } from './PairBlock';

// A phone connects and disconnects without telling this page, so poll while open.
const POLL_MS = 5000;

// What the speaker's own radio knows: the name phones see, whether it can be found now,
// and who has paired. Pair sits in the bar at the bottom. The speaker cannot be made
// unfindable early (the API has no call for it), so while it can be found the bar has no
// Stop: the window closes by itself.
export function BluetoothSettings({
  speaker,
  initial,
}: {
  readonly speaker: string;
  readonly initial: BluetoothStatus;
}): ReactElement {
  const { t } = useI18n();
  // The page's one copy of the speaker's Bluetooth (hooks/speaker/store.ts): the row's
  // summary above reads it too. Only the newest read lands there.
  const status = useSpeakerResource('bluetooth', speaker) ?? initial;
  const [result, setResult] = useState('');
  const [pairing, setPairing] = useState(false);
  const [until, setUntil] = useState(() => windowOf(speaker));
  const refresh = useCallback(async () => {
    await refreshResource('bluetooth', speaker);
  }, [speaker]);
  // A hidden page does not poll the speaker.
  const visible = usePageVisible();
  useEffect(() => {
    if (!visible) return undefined;
    const id = window.setInterval(refresh, POLL_MS);
    return () => window.clearInterval(id);
  }, [refresh, visible]);

  const forget = async (device: BluetoothDevice) => {
    setResult('');
    // A poll sent before "forget" would bring the device back.
    discardResource('bluetooth', speaker);
    try {
      await forgetBluetoothDevice(device.address, speaker);
    } catch (e) {
      const failed = t('bluetoothForgetFailed', { name: device.name || device.address });
      setResult(failureText(e, failed, t));
    }
    await refresh();
  };

  const pair = async () => {
    setPairing(true);
    try {
      await pairBluetooth(speaker);
      const closes = Date.now() + PAIR_WINDOW_MS;
      rememberWindow(speaker, closes);
      setUntil(closes);
      setResult(''); // the block says it is findable, for as long as the speaker reports that
    } catch (e) {
      setResult(failureText(e, t('bluetoothPairError'), t));
    }
    setPairing(false);
    await refresh();
  };

  return (
    <>
      <SetMenu>
        <PairBlock alias={status.alias} findable={status.discoverable} until={until} />
      </SetMenu>
      <PairedDevices
        devices={status.devices ?? []}
        onForget={(d) => {
          void forget(d);
        }}
      />
      {result !== '' && (
        <Hint error role="status" followed>
          {result}
        </Hint>
      )}
      {!status.discoverable && (
        <Frame>
          <Button
            wide
            variant="stockholm"
            disabled={pairing}
            busy={pairing}
            onPress={() => {
              void pair();
            }}
          >
            {t('bluetoothPair')}
          </Button>
        </Frame>
      )}
    </>
  );
}
