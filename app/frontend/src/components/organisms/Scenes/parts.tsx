// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { View } from 'react-native';
import { Button } from '../../atoms/Button';
import { Hint } from '../../atoms/Hint';
import { Frame } from '../../molecules/SaveBar';
import { Sheet } from '../../molecules/Sheet';
import { useEscape } from '../../../hooks/useEscape';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import { TopBar } from '../TopBar';
import { e } from './pageLook';

// What every page about a scene is given.
export interface PageProps {
  readonly title: string;
  readonly onMenu: () => void;
  readonly onClose: () => void;
  readonly selected: SelectedRoom;
}

// A main page with its bar and, at its foot, one button. The last refusal stands
// over it in the same bar: on a long page it would be out of sight anywhere else.
export function Page({
  title,
  level,
  onMenu,
  onBack,
  done,
  disabled = false,
  busy = false,
  error = '',
  onDone,
  children,
}: Pick<PageProps, 'title' | 'onMenu'> & {
  // Which of the page's own levels it shows.
  readonly level?: string;
  readonly onBack: () => void;
  readonly done: string;
  readonly disabled?: boolean;
  readonly busy?: boolean;
  readonly error?: string;
  readonly onDone: () => void;
  readonly children: ReactNode;
}): ReactElement {
  useEscape(true, onBack, true);
  return (
    <Sheet
      label={title}
      {...(level !== undefined && { scrollKey: level })}
      bar={<TopBar onMenu={onMenu} onBack={onBack} icon={null} title={title} />}
    >
      {children}
      <Frame gap={12}>
        {error !== '' && (
          <View style={e.refusal}>
            <Hint error role="alert">
              {error}
            </Hint>
          </View>
        )}
        <Button wide variant="stockholm" disabled={disabled || busy} busy={busy} onPress={onDone}>
          {done}
        </Button>
      </Frame>
    </Sheet>
  );
}
