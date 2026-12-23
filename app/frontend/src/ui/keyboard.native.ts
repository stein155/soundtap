// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import { Keyboard, Platform } from 'react-native';
import { useInsets } from './insets';

// The app draws under the system's bars, and Android then no longer makes the window shorter
// for the keyboard: it lies over the foot of the page, and the page and its layers make room
// for it with this. iOS says it is coming before it moves; Android only once it is there.
const IOS = Platform.OS === 'ios';
const SHOW = IOS ? 'keyboardWillShow' : 'keyboardDidShow';
const HIDE = IOS ? 'keyboardWillHide' : 'keyboardDidHide';

export function useKeyboard(): number {
  const { bottom } = useInsets();
  const [height, setHeight] = useState(() => Keyboard.metrics()?.height ?? 0);
  useEffect(() => {
    const show = Keyboard.addListener(SHOW, (e) => setHeight(e.endCoordinates.height));
    const hide = Keyboard.addListener(HIDE, () => setHeight(0));
    return () => {
      show.remove();
      hide.remove();
    };
  }, []);
  if (height <= 0) return 0;
  // Android counts from the top of its navigation bar, iOS from the foot of the screen.
  return IOS ? height : height + bottom;
}
