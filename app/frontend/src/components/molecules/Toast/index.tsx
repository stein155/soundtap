// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, inheritFont, radiusSm, weight } from '../../../ui/tokens';
import { Bubble } from './Bubble';

export { Bubble } from './Bubble';

const s = StyleSheet.create({
  text: {
    ...inheritFont,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    fontSize: 13.5,
    ...weight(600),
    color: color.onInk,
  },
  close: {
    ...asDiv,
    width: 28,
    height: 28,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radiusSm,
    opacity: 0.8,
    cursor: 'pointer',
  },
  // Underlined in the toast's own colour: the accent is the toast's background.
  undo: {
    ...asDiv,
    flexShrink: 0,
    minHeight: 32,
    paddingHorizontal: 10,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radiusSm,
    cursor: 'pointer',
  },
  undoText: {
    ...inheritFont,
    fontSize: 13.5,
    ...weight(700),
    color: color.onInk,
    textDecorationLine: 'underline',
  },
});

// A short message floating above the player: what just failed, and a way to dismiss it.
export function Toast({
  message,
  onDismiss,
  onUndo,
  undoLabel,
}: {
  readonly message: string;
  readonly onDismiss: () => void;
  readonly onUndo?: (() => void) | undefined;
  // The action's name, when it is not "Undo".
  readonly undoLabel?: string;
}): ReactElement {
  const { t } = useI18n();
  return (
    <Bubble role="alert">
      <Text style={s.text}>{message}</Text>
      {onUndo && (
        <Tap
          onPress={() => {
            onDismiss();
            onUndo();
          }}
          style={s.undo}
        >
          <Text style={s.undoText}>{undoLabel ?? t('undo')}</Text>
        </Tap>
      )}
      <Tap label={t('close')} onPress={onDismiss} style={s.close}>
        <Icon.close width={16} height={16} style={{ display: 'block', color: color.onInk }} />
      </Tap>
    </Bubble>
  );
}
