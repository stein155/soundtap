// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import {
  Animated,
  ScrollView,
  StyleSheet,
  View,
  type StyleProp,
  type ViewStyle,
} from 'react-native';
import { useEnter } from '../../../ui/motion';
import { appFrame, asDiv, color, noLayer, noScrollbar, safeBottomPad } from '../../../ui/tokens';

const s = StyleSheet.create({
  frame: {
    ...asDiv,
    ...appFrame,
    position: 'relative',
    flexDirection: 'column',
    overflow: 'hidden',
    backgroundColor: color.bg,
  },
  middle: { flexGrow: 1, flexShrink: 1, flexBasis: 0, minHeight: 0 },
  scroller: { ...noScrollbar, ...noLayer },
  // Leaves room below the content for the docked player and speaker bars.
  scroll: { paddingBottom: 32 },
  scrollDocked: { paddingBottom: safeBottomPad(158, 16) },
  // A page that scrolls itself, above the docked bars (128px, see .minibar and .spkbar).
  main: { ...asDiv, flexDirection: 'column' },
  mainDocked: { paddingBottom: safeBottomPad(128, 16) },
});

// The main part, fading in each time the page changes between the start page and another:
// keyed by which one it is, so its entrance runs again for the one that comes.
function FadeIn({
  style,
  children,
}: {
  readonly style: StyleProp<ViewStyle>;
  readonly children: ReactNode;
}): ReactElement {
  const pageIn = useEnter({ opacity: 0 }, 'base');
  return (
    <Animated.View role="main" style={[style, pageIn]}>
      {children}
    </Animated.View>
  );
}

// The app frame: a header, a scrolling middle, what is docked at the bottom, and what is
// layered on top of it (banners, sheets). A page with a bar of its own takes the place of the
// header and the middle.
export function AppShell({
  header,
  footer,
  overlays,
  page,
  children,
}: {
  readonly header?: ReactNode;
  readonly footer?: ReactNode;
  readonly overlays?: ReactNode;
  readonly page?: ReactNode;
  readonly children?: ReactNode;
}): ReactElement {
  const docked = Boolean(footer);
  const hasPage = Boolean(page);
  return (
    <View style={s.frame}>
      {hasPage ? (
        <FadeIn key="page" style={[s.main, s.middle, docked && s.mainDocked]}>
          {page}
        </FadeIn>
      ) : (
        <>
          {header}
          <FadeIn key="home" style={s.middle}>
            <ScrollView
              style={[s.middle, s.scroller]}
              contentContainerStyle={[s.scroll, docked && s.scrollDocked]}
              showsVerticalScrollIndicator={false}
            >
              {children}
            </ScrollView>
          </FadeIn>
        </>
      )}
      {footer}
      {overlays}
    </View>
  );
}
