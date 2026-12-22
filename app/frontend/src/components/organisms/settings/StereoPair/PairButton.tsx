// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Button } from '../../../atoms/Button';
import { Frame } from '../../../molecules/SaveBar';
import { Hint } from '../../../atoms/Hint';

// The button that pairs, under what went wrong the last time.
export function PairButton({
  label,
  busy,
  error,
  onPress,
}: {
  readonly label: string;
  readonly busy: boolean;
  readonly error: string;
  readonly onPress: () => Promise<void>;
}): ReactElement {
  return (
    <Frame gap={12}>
      {error !== '' && (
        <Hint error followed>
          {error}
        </Hint>
      )}
      <Button
        wide
        variant="stockholm"
        disabled={busy}
        onPress={() => {
          void onPress();
        }}
      >
        {label}
      </Button>
    </Frame>
  );
}
