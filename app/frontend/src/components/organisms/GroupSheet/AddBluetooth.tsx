// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { Hint } from '../../atoms/Hint';
import { TextButton } from '../../atoms/TextButton';
import { useI18n, type I18nKey } from '../../../lib/i18n';
import { findBluetoothOutputs } from '../../../lib/api/multiroom';
import type { MultiroomClient } from '../../../lib/types';
import { speakerArg } from '../../../hooks/rooms/household';
import type { Room } from '../../../hooks/useRooms';
import { OUTPUTS_SHOWN } from './outputsShown';

// How long the leader looks for Bluetooth devices after it is asked (btout.ScanTime), and
// the time its last answer takes to come in, before the list is read again.
const BT_SEARCH_MS = 17000;

const s = StyleSheet.create({ bt: { paddingTop: 16, paddingBottom: 4 } });

// What the search offers and does: whether there is one, whether it runs, and whether the
// last one ended with a Bluetooth device to switch on.
export interface BluetoothSearch {
  readonly able: boolean;
  readonly looking: boolean;
  readonly found: boolean;
  readonly search: () => void;
}

const offBluetooth = (d: MultiroomClient) => d.kind === 'bluetooth' && !d.member;

// The Bluetooth search of a leader whose speaker can send to Bluetooth devices: asked for
// by the owner alone, as it takes the radio for a while. `found` is false once a search
// ended with no Bluetooth device to switch on in the list.
export function useBluetoothSearch(
  lead: Room,
  others: MultiroomClient[],
  reload: () => Promise<void>
): BluetoothSearch {
  const speaker = speakerArg(lead);
  const [able, setAble] = useState(true);
  const [looking, setLooking] = useState(false);
  const [found, setFound] = useState(true);
  const searched = useRef(false);
  const offered = others.some(offBluetooth);

  useEffect(() => {
    if (!looking) return undefined;
    const timer = setTimeout(() => {
      void reload().finally(() => setLooking(false));
    }, BT_SEARCH_MS);
    return () => clearTimeout(timer);
  }, [looking, reload]);

  // Once the search is over: is there a device to switch on, new or found again?
  useEffect(() => {
    if (looking || !searched.current) return;
    searched.current = false;
    setFound(offered);
  }, [looking, offered]);

  return {
    able: OUTPUTS_SHOWN && able && lead.sources.includes('BLUETOOTH'),
    looking,
    found,
    search: () => {
      setFound(true);
      setLooking(true);
      searched.current = true;
      void findBluetoothOutputs(speaker).then((answer) => {
        if (answer === 'started') return;
        // A leader that cannot send to Bluetooth drops the offer; one that could not be
        // asked keeps it, to be tried again.
        if (answer === 'cannot') setAble(false);
        searched.current = false;
        setLooking(false);
      });
    },
  };
}

// The line of a Bluetooth device that is off while another plays along: the leader plays to
// one at a time and turns a second down.
export function bluetoothNote(d: MultiroomClient, others: MultiroomClient[]): I18nKey | undefined {
  if (!offBluetooth(d)) return undefined;
  return others.some((o) => o.kind === 'bluetooth' && o.member) ? 'btOutputOne' : undefined;
}

// Under the rows: the search for a Bluetooth speaker to add, and what it is doing.
export function AddBluetooth({ bt }: { readonly bt: BluetoothSearch }): ReactElement {
  const { t } = useI18n();
  return (
    <View style={s.bt}>
      <TextButton onPress={bt.search} disabled={bt.looking}>
        {t('btOutputAdd')}
      </TextButton>
      {bt.looking && <Hint role="status">{t('btOutputLooking')}</Hint>}
      {!bt.looking && !bt.found && <Hint role="status">{t('btOutputNone')}</Hint>}
    </View>
  );
}
