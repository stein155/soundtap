// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Grip } from '../../../atoms/Grip';
import { Icon } from '../../../atoms/Icon';
import { SetMenu } from '../../../molecules/SetMenu';
import { SheetModal } from '../../../molecules/SheetModal';
import { useI18n } from '../../../../lib/i18n';
import type { BluetoothDevice } from '../../../../lib/api';
import { paragraph } from '../../../../ui/roles';
import { Tap } from '../../../../ui/Tap';
import {
  asDiv,
  color,
  gutter,
  inheritFont,
  leading,
  safeBottom,
  weight,
  wrapAnywhere,
} from '../../../../ui/tokens';
import { Dot, LIVE, Tile } from './parts';

const s = StyleSheet.create({
  head: {
    ...asDiv,
    minHeight: 56,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 8,
    paddingHorizontal: gutter,
  },
  headLabel: { ...inheritFont, flexGrow: 1, flexShrink: 1, fontSize: 15, color: color.ink },
  count: { ...inheritFont, fontSize: 13, color: color.ink3 },
  device: {
    ...asDiv,
    minHeight: 64,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 8,
    paddingLeft: gutter,
    paddingRight: 6,
  },
  text: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  name: { ...inheritFont, ...wrapAnywhere, fontSize: 15, ...weight(600), color: color.ink },
  state: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 6, marginTop: 2 },
  live: { ...inheritFont, fontSize: 12, color: color.ink2 },
  before: {
    ...inheritFont,
    marginTop: 2,
    fontSize: 12,
    lineHeight: leading(12, 1.45),
    color: color.ink3,
  },
  more: {
    ...asDiv,
    width: 44,
    height: 44,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
  },
  sheet: { ...asDiv, paddingHorizontal: 16, paddingBottom: safeBottom(28) },
  ask: { ...asDiv, alignItems: 'center', paddingTop: 18, paddingBottom: 20 },
  askTitle: {
    ...inheritFont,
    marginTop: 14,
    fontSize: 17,
    ...weight(700),
    textAlign: 'center',
    color: color.ink,
  },
  askBody: {
    ...inheritFont,
    maxWidth: 260,
    marginTop: 6,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    textAlign: 'center',
    color: color.ink3,
  },
  actions: { ...asDiv, gap: 10 },
  full: { width: '100%' },
});

const nameOf = (d: BluetoothDevice) => d.name || d.address;

// One paired device: what it is called, whether it is connected now, and its "…", which
// asks before it is forgotten. The speaker does not say what kind of device it is, so each
// has the Bluetooth glyph rather than a phone's or a laptop's.
function DeviceRow({
  device,
  onMore,
}: {
  readonly device: BluetoothDevice;
  readonly onMore: () => void;
}): ReactElement {
  const { t } = useI18n();
  const name = nameOf(device);
  return (
    <View style={s.device}>
      <Tile icon="bluetooth" size={40} />
      <View style={s.text}>
        <Text style={s.name}>{name}</Text>
        {device.connected ? (
          <View style={s.state}>
            <Dot colour={LIVE} />
            <Text style={s.live}>{t('bluetoothConnected')}</Text>
          </View>
        ) : (
          <Text style={s.before}>{t('bluetoothPairedBefore')}</Text>
        )}
      </View>
      <Tap label={t('bluetoothMoreFor', { name })} popup="dialog" onPress={onMore} style={s.more}>
        <Icon.more width={20} height={20} style={{ display: 'block', color: color.ink }} />
      </Tap>
    </View>
  );
}

// Asks before a device is forgotten, in a sheet from the bottom: it has to pair again after.
function ForgetSheet({
  device,
  onForget,
  onClose,
}: {
  readonly device: BluetoothDevice | null;
  readonly onForget: (device: BluetoothDevice) => void;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  // The device stays named while the sheet slides away after a choice.
  const [shown, setShown] = useState(device);
  if (device && device !== shown) setShown(device);
  const title = shown ? t('bluetoothForgetAsk', { name: nameOf(shown) }) : '';
  return (
    <SheetModal open={device !== null} onClose={onClose} label={title} frame="form">
      {(close) => (
        <View style={s.sheet}>
          <Grip />
          <View style={s.ask}>
            <Tile icon="bluetooth" size={48} />
            <Text role="heading" aria-level={2} style={s.askTitle}>
              {title}
            </Text>
            <Text {...paragraph} style={s.askBody}>
              {t('bluetoothForgetBody')}
            </Text>
          </View>
          <View style={s.actions}>
            <Button
              variant="destructive"
              onPress={() => {
                close();
                if (shown) onForget(shown);
              }}
            >
              {t('wifiForget')}
            </Button>
            <Button variant="ghost" style={s.full} onPress={close}>
              {t('cancel')}
            </Button>
          </View>
        </View>
      )}
    </SheetModal>
  );
}

// The phones and tablets that paired, folded under one row that says how many; each can
// be forgotten on its own.
export function PairedDevices({
  devices,
  onForget,
}: {
  readonly devices: BluetoothDevice[];
  readonly onForget: (device: BluetoothDevice) => void;
}): ReactElement {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [asking, setAsking] = useState<BluetoothDevice | null>(null);
  if (devices.length === 0)
    return (
      <SetMenu>
        <View style={s.head}>
          <Text style={s.headLabel}>{t('bluetoothDevices')}</Text>
          <Text style={s.count}>{t('bluetoothNoDevices')}</Text>
        </View>
      </SetMenu>
    );
  const Chevron = open ? Icon.chevronUp : Icon.chevronDown;
  return (
    <>
      <SetMenu>
        <Tap expanded={open} onPress={() => setOpen(!open)} style={s.head}>
          <Text style={s.headLabel}>{t('bluetoothDevices')}</Text>
          <Text style={s.count}>{devices.length}</Text>
          <Chevron
            width={18}
            height={18}
            strokeWidth={2}
            aria-hidden="true"
            style={{ display: 'block', color: color.ink3 }}
          />
        </Tap>
        {open &&
          devices.map((d) => <DeviceRow key={d.address} device={d} onMore={() => setAsking(d)} />)}
      </SetMenu>
      <ForgetSheet device={asking} onForget={onForget} onClose={() => setAsking(null)} />
    </>
  );
}
