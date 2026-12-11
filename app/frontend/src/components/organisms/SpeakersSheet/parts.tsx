// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { ScrollView, View } from 'react-native';
import { ModelArt } from '../../molecules/ModelArt';
import { useDrawingDisc } from '../../molecules/ModelArt/disc';
import { useSheetScroll } from '../../molecules/SheetModal';
import { noLayer, noScrollbar } from '../../../ui/tokens';
import { sp } from './look';

// A speaker's drawing on a grey disc.
export function Disc({
  model,
  small = false,
}: {
  readonly model?: string | undefined;
  readonly small?: boolean;
}): ReactElement {
  const lift = useDrawingDisc();
  return (
    <View aria-hidden style={[sp.disc, small && sp.smallDisc, lift]}>
      <ModelArt model={model} />
    </View>
  );
}

// The sheet's body under its head: it scrolls when it holds more than fits, and tells the
// sheet whether it is at its top.
export function SheetBody({ children }: { readonly children: ReactNode }): ReactElement {
  const report = useSheetScroll();
  return (
    <ScrollView
      style={[sp.body, noLayer, noScrollbar]}
      showsVerticalScrollIndicator={false}
      contentContainerStyle={[sp.bodyIn, noLayer]}
      scrollEventThrottle={16}
      onScroll={(e) => report(e.nativeEvent.contentOffset.y)}
    >
      {children}
    </ScrollView>
  );
}
