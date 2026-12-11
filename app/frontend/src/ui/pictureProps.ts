// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { StyleProp, ViewStyle } from 'react-native';

// What ui/Picture takes, on the web and in the app. `blur` is the app's: the web blurs by
// the page's own filter (ui/tokens.ts pageFilter).
export interface PictureProps {
  readonly uri: string;
  readonly fit: 'cover' | 'contain';
  readonly style?: StyleProp<ViewStyle>;
  readonly blur?: number;
  readonly onSize?: (width: number, height: number) => void;
  readonly onError?: () => void;
}
