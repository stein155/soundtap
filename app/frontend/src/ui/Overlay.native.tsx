// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { ScrollView } from 'react-native';
import { useEscape } from '../hooks/useEscape';
import { color } from './tokens';
import { Window } from './Window';

export function Overlay({
  label,
  onClose,
  children,
}: {
  readonly label: string;
  readonly onClose: () => void;
  readonly children: ReactNode;
}): ReactElement {
  useEscape(true, onClose);
  return (
    <Window visible animationType="fade" onRequestClose={onClose}>
      <ScrollView
        aria-label={label}
        style={{ flex: 1, backgroundColor: color.bg }}
        contentContainerStyle={{ flexGrow: 1 }}
      >
        {children}
      </ScrollView>
    </Window>
  );
}
