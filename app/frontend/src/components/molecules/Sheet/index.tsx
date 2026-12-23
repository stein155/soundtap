// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, useState, type ReactElement } from 'react';
import {
  Animated,
  ScrollView,
  StyleSheet,
  View,
  type LayoutChangeEvent,
  type ScrollViewInstance,
} from 'react-native';
import { useEscape } from '../../../hooks/useEscape';
import { useFocusMemory } from '../../../hooks/useFocusMemory';
import { useScrollMemory } from '../../../hooks/useScrollMemory';
import { useI18n } from '../../../lib/i18n';
import { useAboveDock } from '../../../ui/aboveDock';
import { mark } from '../../../ui/mark';
import { useEnter, usePush } from '../../../ui/motion';
import { PageEnter, usePageEnter } from '../../../ui/pageEnter';
import { asDiv, color, gutterOf, safeBottom, thinScrollbar } from '../../../ui/tokens';
import { useDesktop } from '../../../ui/useDesktop';
import { useNav } from '../../../ui/useNav';
import { useSheetScroll } from '../SheetModal/scroll';
import { SheetHeader } from './Header';
import type { SheetProps } from './types';

// The page's side margin, and the readable column a wide window without the menu beside the
// page (a TV) keeps the page in. With the menu beside it the page takes the whole width, as
// the start page does (choice 33).
const GUTTER = 16;
const COLUMN = 640;

const s = StyleSheet.create({
  page: { ...asDiv, flex: 1, minHeight: 0, flexDirection: 'column', backgroundColor: color.bg },
  body: { flex: 1, minHeight: 0, ...thinScrollbar },
  // A column down to the bottom of the screen: a Save bar sits at the bottom of a short page
  // (its margin-top: auto) and sticks there on a long one.
  content: { flexGrow: 1, paddingBottom: safeBottom(32) },
  // Above the docked bars, which keep clear of the home indicator themselves.
  contentDocked: { paddingBottom: 32 },
  inner: { ...asDiv, flexGrow: 1, flexDirection: 'column' },
});

// The page every list and browse view uses: one shared header (back, title, close) over a
// scrolling body. It fills what holds it. Escape and the phone's back do what the back
// chevron does. Each browse level (scrollKey) slides in as it comes and keeps its own scroll
// position: going back lands where you were, going deeper starts at the top.
export function Sheet({
  onExit,
  onBack,
  backLabel,
  headline,
  label,
  bar,
  field,
  toolbar,
  scrollKey,
  action,
  children,
}: SheetProps): ReactElement {
  const { t } = useI18n();
  const report = useSheetScroll();
  const memory = useScrollMemory(scrollKey);
  const desktop = useDesktop();
  const column = useNav() === 'drawer' && desktop;
  const docked = useAboveDock();
  // The app's main page fades its body in as it comes; its bar stays.
  const enters = usePageEnter();
  const bodyIn = useEnter({ opacity: 0 }, 'base');
  const pushIn = usePush(scrollKey);
  const [width, setWidth] = useState(0);
  const gutter = column ? Math.max(GUTTER, (width - COLUMN) / 2) : GUTTER;
  // The same stack of back handlers as the layers', so a layer opened over this page takes
  // Escape and the phone's back first.
  useEscape(!!onBack, () => onBack?.());
  const name = label || (typeof headline === 'string' ? headline : undefined);
  const page = useRef<unknown>(null);
  const body = useRef<ScrollViewInstance | null>(null);
  // The keyboard's place on the page across its levels (the web's).
  useFocusMemory(true, scrollKey, page, body);
  return (
    <View
      ref={(el) => {
        page.current = el;
      }}
      tabIndex={-1}
      role="region"
      aria-label={name}
      style={s.page}
    >
      {bar ?? (
        <SheetHeader
          field={field}
          headline={headline}
          back={onBack}
          backLabel={backLabel || t('back')}
          exit={onExit}
          action={action}
        />
      )}
      {toolbar}
      <ScrollView
        ref={(el) => {
          body.current = el;
          memory.ref(el);
        }}
        style={s.body}
        contentContainerStyle={[
          s.content,
          docked && s.contentDocked,
          { paddingHorizontal: gutter },
        ]}
        keyboardShouldPersistTaps="handled"
        scrollEventThrottle={16}
        onLayout={(e: LayoutChangeEvent) => setWidth(e.nativeEvent.layout.width)}
        onContentSizeChange={memory.onContentSizeChange}
        onScroll={(e) => {
          memory.onScroll(e);
          report(e.nativeEvent.contentOffset.y);
        }}
      >
        <Animated.View
          {...mark('sheet-body')}
          style={[s.inner, gutterOf(GUTTER), pushIn ?? (enters && bodyIn)]}
        >
          <PageEnter.Provider value={false}>{children}</PageEnter.Provider>
        </Animated.View>
      </ScrollView>
    </View>
  );
}
