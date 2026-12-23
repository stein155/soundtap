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
import { AboveDock } from '../../../ui/aboveDock';
import type { EdgeMenu } from '../../../ui/edgeMenu';
import { useEdgeSwipe } from '../../../ui/edgeSwipe';
import { HideForKeyboard } from '../../../ui/HideForKeyboard';
import { useKeyboard } from '../../../ui/keyboard';
import { useEnter } from '../../../ui/motion';
import { WindowTop } from '../../../ui/windowTop';
import { PageEnter } from '../../../ui/pageEnter';
import { appFrame, asDiv, color, dockRoom, noLayer, noScrollbar } from '../../../ui/tokens';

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
  // The menu beside the page (nav), and the page's column, where the dock sits.
  beside: { flexDirection: 'row' },
  column: { position: 'relative', flexDirection: 'column', minWidth: 0 },
  scroller: { ...noScrollbar, ...noLayer },
  // Leaves room below the content for the docked player and speaker bars (dockRoom).
  scroll: { paddingBottom: 32 },
  scrollDocked: { paddingBottom: dockRoom(30) },
  // A page that scrolls itself ends at the docked bars.
  main: { ...asDiv, flexDirection: 'column' },
  mainDocked: { paddingBottom: dockRoom(0) },
});

// The start page's middle, fading in each time it comes back: keyed, so its entrance runs
// again. Another page fades its own body in (ui/pageEnter.ts).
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
// header and the middle. A window with room for it has the menu beside all that (nav). On an
// iPhone a swipe from the left edge goes back, or opens the menu it is given.
export function AppShell({
  nav,
  header,
  footer,
  overlays,
  page,
  menu,
  children,
}: {
  readonly nav?: ReactNode;
  readonly header?: ReactNode;
  readonly footer?: ReactNode;
  readonly overlays?: ReactNode;
  readonly page?: ReactNode;
  readonly menu?: EdgeMenu;
  readonly children?: ReactNode;
}): ReactElement {
  const docked = Boolean(footer);
  const keyboard = useKeyboard();
  const edge = useEdgeSwipe(menu);
  const hasPage = Boolean(page);
  const hasNav = Boolean(nav);
  const content = (
    <>
      {hasPage ? (
        <View key="page" role="main" style={[s.main, s.middle, docked && s.mainDocked]}>
          <PageEnter.Provider value>
            <AboveDock.Provider value={docked}>{page}</AboveDock.Provider>
          </PageEnter.Provider>
        </View>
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
      <HideForKeyboard>{footer}</HideForKeyboard>
    </>
  );
  return (
    <View style={[s.frame, keyboard > 0 && { paddingBottom: keyboard }]} {...edge}>
      {hasNav ? (
        <View style={[s.middle, s.beside]}>
          {nav}
          <View style={[s.middle, s.column]}>
            <WindowTop.Provider value>{content}</WindowTop.Provider>
          </View>
        </View>
      ) : (
        <WindowTop.Provider value>{content}</WindowTop.Provider>
      )}
      {overlays}
    </View>
  );
}
