// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement, type ReactNode } from 'react';
import {
  Animated,
  Pressable,
  StyleSheet,
  useWindowDimensions,
  View,
  type ViewStyle,
} from 'react-native';
import { useEscape } from '../../../hooks/useEscape';
import { useI18n } from '../../../lib/i18n';
import { AboveDock } from '../../../ui/aboveDock';
import { isCovered, LayerId, useLayerOpen } from '../../../ui/layerTop';
import { useInsets } from '../../../ui/insets';
import { useKeyboard } from '../../../ui/keyboard';
import { useReducedMotion } from '../../../ui/motion';
import { color, dim, radius } from '../../../ui/tokens';
import { tvSkip } from '../../../ui/tvFocus';
import { useDesktop } from '../../../ui/useDesktop';
import { NAV_WIDTH, useNav } from '../../../ui/useNav';
import { WindowTop } from '../../../ui/windowTop';
import { frameStyle, round, type SheetFrame } from './frames';
import { LayerMotion } from './gesture';
import { LayerHost } from './host';
import { SheetScroll } from './scroll';
import type { SheetVariant } from './variant';

export { SheetScroll, useSheetScroll } from './scroll';
export type { SheetFrame } from './frames';
export type { SheetVariant } from './variant';

interface Props {
  readonly open: boolean;
  readonly onClose: () => void;
  // The dialog's accessible name.
  readonly label: string;
  readonly variant?: SheetVariant;
  // How the layer is framed beyond its variant (frames.ts).
  readonly frame?: SheetFrame | undefined;
  // The content, or a function of the sheet's own close.
  readonly children: ReactNode | ((close: () => void) => ReactNode);
}

// As wide as the widest phone; a wide window keeps a layer a column of reading width in the
// middle, with the app still around it. Now playing keeps the app's width: it is a picture.
const PHONE = 440;
const COLUMN = 560;
// A dialog's margin from the window's edges (center).
const DIALOG_GUTTER = 24;

const s = StyleSheet.create({
  overlay: { flex: 1, alignItems: 'center', justifyContent: 'flex-end' },
  left: { alignItems: 'flex-start', justifyContent: 'flex-start' },
  center: { justifyContent: 'center', padding: DIALOG_GUTTER },
  dim: { ...StyleSheet.absoluteFill, backgroundColor: dim },
  sheet: {
    width: '100%',
    backgroundColor: color.bg,
    borderTopLeftRadius: radius,
    borderTopRightRadius: radius,
    overflow: 'hidden',
  },
  full: { borderRadius: 0 },
  dialog: {
    width: '100%',
    maxWidth: 340,
    borderRadius: 14,
    backgroundColor: color.surface,
    boxShadow: '0 10px 40px rgba(0, 0, 0, 0.3)',
  },
  drawer: {
    width: '85%',
    maxWidth: 332,
    height: '100%',
    backgroundColor: color.surface,
    boxShadow: '10px 0 30px rgba(0, 0, 0, 0.18)',
  },
  // Until the layer is on the screen. Android lays an app's window out a few frames short of
  // the screen at first (without the status and navigation bars), and a sheet moved off the
  // foot of the full screen showed its top edge over the dock for those frames.
  unseen: { opacity: 0 },
  // The dialog takes the focus itself as it opens; its controls keep their rings.
  box: { outlineWidth: 0 },
});

// What stays clear above the layer. In a wide window the full-height one stops short of the
// top too: flush with it, it read as a page of its own and not as a layer over the app.
function gapAbove(variant: SheetVariant, desktop: boolean, top: number): number {
  if (variant === 'sheet') return Math.max(56, top + 8);
  if (variant === 'full' && desktop) return Math.max(48, top + 8);
  return 0;
}

// The player as wide as the page's column beside the menu (column); any other layer a
// column of reading width.
function widthFor(desktop: boolean, frame: SheetFrame | undefined, column: number): number {
  if (!desktop) return PHONE;
  return frame === 'player' ? column : COLUMN;
}

// With the menu beside the page, a layer stands over the page's column and leaves the menu
// (and on macOS the window's buttons) clear; its shade still covers both.
function useBesideMenu(variant: SheetVariant): { menu: number; beside: false | ViewStyle } {
  const nav = useNav();
  const menu = nav === 'drawer' ? 0 : NAV_WIDTH[nav];
  const gutter = variant === 'dialog' ? DIALOG_GUTTER : 0;
  return { menu, beside: menu > 0 && { paddingLeft: menu + gutter } };
}

// What the layer has to stand in: the window above the on-screen keyboard. The keyboard covers
// the home indicator's area, so nothing keeps clear of that while it is up.
function useRoom(variant: SheetVariant) {
  const { width, height } = useWindowDimensions();
  const { top, bottom } = useInsets();
  const keyboard = useKeyboard();
  const gutter = variant === 'dialog' ? DIALOG_GUTTER : 0;
  return {
    width,
    height: height - keyboard,
    top,
    bottom: keyboard > 0 ? 0 : bottom,
    above: keyboard > 0 && { paddingBottom: keyboard + gutter },
  };
}

// What is behind the layer, darkened; a tap on it closes the layer. A page fills a phone; in a
// wide window it is a column over the page behind it, and a tap beside it (no onPress) does not
// lose what was filled in.
function Shade({
  motion,
  onPress,
}: {
  readonly motion: LayerMotion;
  readonly onPress: (() => void) | undefined;
}): ReactElement {
  const { t } = useI18n();
  return (
    <Animated.View style={[s.dim, { opacity: motion.shade }]}>
      {onPress && (
        <Pressable
          style={StyleSheet.absoluteFill}
          onPress={onPress}
          // A button, so its name is read out: a name without a role is not.
          role="button"
          aria-label={t('dismiss')}
          testID="sheet-dim"
          tabIndex={-1}
          {...tvSkip()}
        />
      )}
    </Animated.View>
  );
}

// How the layer moves with its motion: a sheet slides, the drawer comes from the left, a
// page fades, a dialog pops.
function moved(variant: SheetVariant, size: number, motion: LayerMotion) {
  const by = (to: number) => motion.away.interpolate({ inputRange: [0, 1], outputRange: [0, to] });
  const fade = motion.away.interpolate({ inputRange: [0, 1], outputRange: [1, 0] });
  const pop = motion.away.interpolate({ inputRange: [0, 1], outputRange: [1, 0.94] });
  return {
    sheet: { transform: [{ translateY: by(size) }] },
    full: { transform: [{ translateY: by(size) }] },
    drawer: { transform: [{ translateX: by(-size) }] },
    page: { opacity: fade },
    dialog: { opacity: fade, transform: [{ scale: pop }] },
  }[variant];
}

// Whether the layer is drawn, whether it is on the screen yet, and its entrance and exit:
// it stays drawn while it leaves, until its exit has run, and its entrance starts once it
// is on the screen.
function useShown(open: boolean, motion: LayerMotion): [boolean, boolean, () => void] {
  const reduced = useReducedMotion();
  const [shown, setShown] = useState(open);
  const [drawn, setDrawn] = useState(false);
  if (open && !shown) setShown(true);
  useEffect(() => {
    if (open && !drawn) return undefined;
    const run = motion.move(open, reduced);
    run.start(({ finished }) => {
      if (finished && !open) {
        setShown(false);
        setDrawn(false);
      }
    });
    return () => run.stop();
  }, [open, drawn, reduced, motion]);
  return [shown, drawn, () => setDrawn(true)];
}

// A layer over the page: a sheet from the bottom, a full-height one, the drawer from the
// left, a plain page that replaces the app (Stockholm's settings: it fades), or a dialog in
// the middle for a question (gesture.ts moves them). Escape and the device's back close it,
// one level at a time, and so does a press on the dim. Where it lives is the platform's
// (host.tsx).
export function SheetModal({
  open,
  onClose,
  label,
  variant = 'sheet',
  frame,
  children,
}: Props): ReactElement {
  // On the back stack below the pages it holds, so back steps out of a page first and
  // closes the layer last.
  useEscape(open, onClose, true);
  const { width, height, top, bottom, above } = useRoom(variant);
  const desktop = useDesktop();
  const { menu, beside } = useBesideMenu(variant);
  const [motion] = useState(() => new LayerMotion());
  const drawer = variant === 'drawer';
  const layerHeight = height - gapAbove(variant, desktop, top);
  const size = drawer ? Math.min(width * 0.85, 332) : layerHeight;
  const [shown, drawn, onShown] = useShown(open, motion);
  // On top once its window is up: a row asking for the remote's focus before that asks in
  // vain (ui/tvFocus.native.tsx).
  const layer = useLayerOpen(shown && drawn);
  useEffect(() => {
    motion.configure({ variant, size, onClose, onTop: () => !isCovered(layer) });
  }, [motion, variant, size, onClose, layer]);
  const wide = widthFor(desktop, frame, width - menu);
  const look = {
    sheet: [s.sheet, { height: layerHeight, maxWidth: wide }],
    full: [s.sheet, desktop ? round : s.full, { height: layerHeight, maxWidth: wide }],
    page: [s.sheet, s.full, { height, maxWidth: wide }],
    drawer: [s.drawer],
    dialog: [s.dialog],
  }[variant];
  const body = typeof children === 'function' ? children(onClose) : children;
  return (
    <LayerHost visible={shown} onShown={onShown} onBack={onClose} motion={motion}>
      <View
        style={[
          s.overlay,
          beside,
          drawer && s.left,
          variant === 'dialog' && s.center,
          above,
          !drawn && s.unseen,
        ]}
      >
        {(variant !== 'page' || desktop) && (
          <Shade motion={motion} onPress={variant === 'page' ? undefined : onClose} />
        )}
        <Animated.View
          role="dialog"
          aria-modal
          aria-label={label}
          tabIndex={-1}
          style={[
            look,
            s.box,
            frame && frameStyle(frame, { height, top, bottom }),
            moved(variant, size, motion),
          ]}
          {...motion.pan.panHandlers}
        >
          <SheetScroll.Provider value={motion.report}>
            <AboveDock.Provider value={false}>
              <LayerId.Provider value={layer}>
                <WindowTop.Provider value={false}>{body}</WindowTop.Provider>
              </LayerId.Provider>
            </AboveDock.Provider>
          </SheetScroll.Provider>
        </Animated.View>
      </View>
    </LayerHost>
  );
}
