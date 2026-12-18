// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, useState, type ReactElement, type Ref } from 'react';
import { StyleSheet, View, type LayoutChangeEvent, type ScrollViewInstance } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, shadow } from '../../../ui/tokens';

export interface RailArrows {
  readonly wrap: { onPointerEnter?: () => void; onPointerLeave?: () => void };
  readonly scroll: {
    ref?: Ref<ScrollViewInstance | null>;
    scrollEventThrottle?: number;
    onScroll?: (e: { nativeEvent: { contentOffset: { x: number } } }) => void;
    onLayout?: (e: LayoutChangeEvent) => void;
    onContentSizeChange?: (width: number) => void;
  };
  readonly arrows: ReactElement | null;
}

const a = StyleSheet.create({
  // A round button over the row's end, on the middle of its cards.
  arrow: {
    ...asDiv,
    ...shadow,
    position: 'absolute',
    top: '50%',
    marginTop: -38,
    width: 40,
    height: 40,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    borderWidth: 1,
    borderStyle: 'solid',
    borderColor: color.border,
    backgroundColor: color.surface2,
    cursor: 'pointer',
  },
  // Over the row, letting the pointer through to the cards between the arrows.
  layer: { ...asDiv, position: 'absolute', top: 0, right: 0, bottom: 0, left: 0 },
  left: { left: 8 },
  right: { right: 8 },
  hovered: { backgroundColor: color.surface3 },
});

const glyph = {
  width: 18,
  height: 18,
  strokeWidth: 2.2,
  style: { display: 'block', color: color.ink },
} as const;
const flipped = { ...glyph.style, transform: 'scaleX(-1)' } as const;
// Within this of an end, the row counts as there.
const SLACK = 4;
// One press moves the row by this much of what shows.
const STEP = 0.8;

const mouse = (): boolean =>
  typeof matchMedia === 'function' && matchMedia('(hover: hover) and (pointer: fine)').matches;

// A mouse has no sideways swipe: over a row that runs on past its ends, a round arrow at
// either end moves it by most of a screen. A keyboard tabs through the cards, which scrolls
// them into view, so the arrows are the pointer's only and not in the tab order.
export function useRailArrows(): RailArrows {
  const ref = useRef<ScrollViewInstance | null>(null);
  const [can] = useState(mouse);
  const [over, setOver] = useState(false);
  const [x, setX] = useState(0);
  const [view, setView] = useState(0);
  const [content, setContent] = useState(0);
  if (!can) return { wrap: {}, scroll: {}, arrows: null };
  const by = (dir: 1 | -1) => () => {
    ref.current?.scrollTo({ x: Math.max(0, x + dir * view * STEP), animated: true });
  };
  const back = over && x > SLACK;
  const on = over && x + view < content - SLACK;
  const button = (dir: 1 | -1) => (
    <Tap
      tabIndex={-1}
      onPress={by(dir)}
      style={[a.arrow, dir < 0 ? a.left : a.right]}
      hoveredStyle={a.hovered}
    >
      <Icon.chevron {...glyph} style={dir < 0 ? flipped : glyph.style} />
    </Tap>
  );
  return {
    wrap: { onPointerEnter: () => setOver(true), onPointerLeave: () => setOver(false) },
    scroll: {
      ref,
      scrollEventThrottle: 16,
      onScroll: (e) => setX(e.nativeEvent.contentOffset.x),
      onLayout: (e) => setView(e.nativeEvent.layout.width),
      onContentSizeChange: (w) => setContent(w),
    },
    arrows:
      back || on ? (
        <View aria-hidden pointerEvents="box-none" style={a.layer}>
          {back && button(-1)}
          {on && button(1)}
        </View>
      ) : null,
  };
}
