// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getCurrentWindow } from '@tauri-apps/api/window';
import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { useI18n } from '../lib/i18n';
import { Tap } from '../ui/Tap';
import { color } from '../ui/tokens';
import { windowButtons } from './chrome';

// The buttons Windows and Linux leave out of a window without the system's frame
// (tauri.windows.conf.json, tauri.linux.conf.json): as Windows draws them there (flat,
// the close red under the pointer), and as GNOME does (round and grey).
const s = StyleSheet.create({
  row: { flexDirection: 'row', alignItems: 'center', flexShrink: 0 },
  win: { width: 46, height: 56, alignItems: 'center', justifyContent: 'center', cursor: 'default' },
  winRow: { marginRight: -6 },
  winHover: { backgroundColor: color.press },
  winClose: { backgroundColor: '#c42b1c' },
  gnome: {
    width: 32,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'default',
  },
  gnomeRow: { gap: 2, marginLeft: 6 },
  dot: {
    width: 24,
    height: 24,
    borderRadius: 12,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: color.press,
  },
  dotHover: { backgroundColor: color.surface3 },
});

type Kind = 'minimize' | 'maximize' | 'close';

function Glyph({ kind, ink }: { readonly kind: Kind; readonly ink: string }): ReactElement {
  const stroke = { stroke: ink, strokeWidth: windowButtons === 'win' ? 1 : 1.5, fill: 'none' };
  return (
    <svg width={10} height={10} viewBox="0 0 10 10" aria-hidden style={{ display: 'block' }}>
      {kind === 'minimize' && <path d="M0.5 5.5h9" {...stroke} strokeLinecap="round" />}
      {kind === 'maximize' && (
        <rect x={0.75} y={0.75} width={8.5} height={8.5} rx={1} {...stroke} />
      )}
      {kind === 'close' && <path d="M1 1l8 8M9 1L1 9" {...stroke} strokeLinecap="round" />}
    </svg>
  );
}

function Button({ kind, label }: { readonly kind: Kind; readonly label: string }): ReactElement {
  const act = () => {
    const w = getCurrentWindow();
    if (kind === 'minimize') void w.minimize();
    else if (kind === 'maximize') void w.toggleMaximize();
    else void w.close();
  };
  if (windowButtons === 'win') {
    return (
      <Tap
        label={label}
        onPress={act}
        style={s.win}
        hoveredStyle={kind === 'close' ? s.winClose : s.winHover}
      >
        {({ hovered }) => (
          <Glyph kind={kind} ink={hovered && kind === 'close' ? '#fff' : color.ink} />
        )}
      </Tap>
    );
  }
  return (
    <Tap label={label} onPress={act} style={s.gnome}>
      {({ hovered }) => (
        <View style={[s.dot, hovered && s.dotHover]}>
          <Glyph kind={kind} ink={color.ink} />
        </View>
      )}
    </Tap>
  );
}

export function WindowControls(): ReactElement | null {
  const { t } = useI18n();
  if (windowButtons !== 'win' && windowButtons !== 'linux') return null;
  return (
    <View style={[s.row, windowButtons === 'win' ? s.winRow : s.gnomeRow]}>
      <Button kind="minimize" label={t('windowMinimize')} />
      <Button kind="maximize" label={t('windowMaximize')} />
      <Button kind="close" label={t('windowClose')} />
    </View>
  );
}
