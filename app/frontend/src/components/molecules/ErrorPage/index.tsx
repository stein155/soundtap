// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { SheetModal } from '../SheetModal';
import type { ReactElement } from 'react';
import { asDiv, color, inheritFont, leading, safeBottom } from '../../../ui/tokens';

const s = StyleSheet.create({
  grab: {
    width: 36,
    height: 4,
    marginTop: 8,
    marginBottom: 2,
    alignSelf: 'center',
    borderRadius: 2,
    backgroundColor: color.grip,
  },
  body: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    paddingTop: 16,
    paddingHorizontal: 16,
    paddingBottom: safeBottom(28),
  },
  message: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 16,
  },
  text: {
    ...inheritFont,
    fontSize: 15,
    lineHeight: leading(15, 1.5),
    color: color.ink,
    textAlign: 'center',
  },
});

// A sheet over the app for a failure that stopped what was asked, as Stockholm's: almost the
// whole height, with its grip, what went wrong, and one button at the bottom. A toast stays
// for what went through.
export function ErrorPage({
  open,
  message,
  onClose,
}: {
  readonly open: boolean;
  readonly message: string;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onClose} label={message} frame="error">
      {(close) => (
        <>
          <View aria-hidden style={s.grab} />
          <View role="alert" style={s.body}>
            <View style={s.message}>
              <Icon.info width={36} height={36} style={{ display: 'block', color: color.ink }} />
              <Text style={s.text}>{message}</Text>
            </View>
            <Button variant="stockholm" wide onPress={close}>
              {t('close')}
            </Button>
          </View>
        </>
      )}
    </SheetModal>
  );
}
