// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { SheetModal } from '../SheetModal';
import { useI18n } from '../../../lib/i18n';
import { useState, type ReactElement, type ReactNode } from 'react';
import { paragraph } from '../../../ui/roles';
import { asDiv, color, inheritFont, leading, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  body: {
    ...asDiv,
    gap: 12,
    paddingTop: 24,
    paddingHorizontal: 20,
    paddingBottom: 20,
  },
  title: { ...inheritFont, fontSize: 17, ...weight(700), color: color.ink, textAlign: 'center' },
  text: {
    ...inheritFont,
    fontSize: 16,
    lineHeight: leading(16, 1.45),
    color: color.ink2,
    textAlign: 'center',
  },
  // The buttons under each other, the one that goes on top: a long label fits whole.
  actions: { ...asDiv, gap: 10, marginTop: 8 },
  button: { width: '100%' },
});

// A short question in a dialog in the middle of the screen before something that takes a
// while or erases something starts, as stock asks: what happens, then go or Cancel.
// Closing it any other way (Escape, back, a tap outside) is Cancel.
export function ConfirmSheet({
  open,
  title,
  body,
  confirmLabel,
  destructive = false,
  onConfirm,
  onClose,
}: {
  readonly open: boolean;
  readonly title: string;
  readonly body: ReactNode;
  readonly confirmLabel: ReactNode;
  // An action that erases something: its button in the danger colour.
  readonly destructive?: boolean;
  readonly onConfirm: () => void;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onClose} label={title} variant="dialog">
      {(close) => (
        <View style={s.body}>
          <Text role="heading" aria-level={2} style={s.title}>
            {title}
          </Text>
          <Text {...paragraph} style={s.text}>
            {body}
          </Text>
          <View style={s.actions}>
            <Button
              variant={destructive ? 'danger' : 'stockholm'}
              style={s.button}
              onPress={() => {
                close();
                onConfirm();
              }}
            >
              {confirmLabel}
            </Button>
            <Button variant="ghost" onPress={close} style={s.button}>
              {t('cancel')}
            </Button>
          </View>
        </View>
      )}
    </SheetModal>
  );
}

// Asks before unsaved edits are dropped, in the app's own sheet instead of the browser's
// dialog: ask(go) runs go at once when nothing is unsaved, otherwise after Discard.
export function useDiscardConfirm(dirty: boolean): {
  ask: (go: () => void) => void;
  sheet: ReactElement;
} {
  const { t } = useI18n();
  const [pending, setPending] = useState<(() => void) | null>(null);
  const ask = (go: () => void): void => {
    if (dirty) setPending(() => go);
    else go();
  };
  const sheet = (
    <ConfirmSheet
      open={pending !== null}
      title={t('discardChanges')}
      body={t('discardChangesBody')}
      confirmLabel={t('discardChangesConfirm')}
      onConfirm={() => pending?.()}
      onClose={() => setPending(null)}
    />
  );
  return { ask, sheet };
}
