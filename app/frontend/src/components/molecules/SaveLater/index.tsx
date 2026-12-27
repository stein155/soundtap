// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import type { StyleProp, ViewStyle } from 'react-native';
import type { Later } from '../../../lib/saveBlob';
import { Button, ButtonLink, type ButtonVariant } from '../../atoms/Button';

// Save, for a file the page could not save by itself (saveBlob's Later): on iOS a link the
// owner taps, or the share sheet, opened straight from the press. The label comes from the
// caller: the crash page has no I18n context.
export function SaveLater({
  later,
  label,
  onFail,
  variant,
  wide,
  style,
}: {
  readonly later: Later;
  readonly label: string;
  readonly onFail: (e: unknown) => void;
  readonly variant: ButtonVariant;
  readonly wide?: boolean;
  readonly style?: StyleProp<ViewStyle>;
}): ReactElement {
  if ('href' in later) {
    return (
      <ButtonLink
        variant={variant}
        wide={wide}
        style={style}
        href={later.href}
        download={later.name}
      >
        {label}
      </ButtonLink>
    );
  }
  return (
    <Button
      variant={variant}
      wide={wide}
      style={style}
      onPress={() => {
        later.share().catch(onFail);
      }}
    >
      {label}
    </Button>
  );
}
