// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  useEffect,
  useRef,
  useState,
  type ReactElement,
  type ReactNode,
  type RefObject,
} from 'react';
import {
  Animated,
  Modal,
  Pressable,
  Text,
  useWindowDimensions,
  View,
  type LayoutChangeEvent,
} from 'react-native';
import { Icon } from '../../atoms/Icon';
import { useEscape } from '../../../hooks/useEscape';
import { useI18n } from '../../../lib/i18n';
import type { Box, Measured } from '../../../ui/measure';
import { focusButton, focusChecked, menuKeyProps } from '../../../ui/menuKeys';
import { LayerId, useLayerOpen } from '../../../ui/layerTop';
import { Tap } from '../../../ui/Tap';
import { tvSkip } from '../../../ui/tvFocus';
import { CURVE, MS } from '../../../ui/curves';
import { lessMotion } from '../../../ui/lessMotion';
import { color } from '../../../ui/tokens';
import { sl } from './look';

const CHOICES = [0, 15, 30, 60, 90];
// How far the menu keeps from its button and from the window's edges.
const OFFSET = 8;
const EDGE = 12;

// Where the menu goes once it knows its own height: over its button, at its start (now
// playing) or its end (a card), under it when there is no room above. Measured from the
// top, as its button is: the window's height leaves out the system bars on one phone and
// not on another, so a menu set from the bottom would stand off by them.
function place(at: Box, start: boolean, win: { width: number }, height: number) {
  const above = at.y - OFFSET - height;
  const vertical = { top: above >= EDGE ? above : at.y + at.height + OFFSET };
  const side = start
    ? { left: Math.max(EDGE, at.x) }
    : { right: Math.max(EDGE, win.width - at.x - at.width) };
  return { ...vertical, ...side };
}

interface Props {
  // Where its button is, while the menu is open.
  readonly at: Box | null;
  readonly start: boolean;
  readonly selected: number;
  readonly trigger: RefObject<Measured | null>;
  readonly onClose: () => void;
  readonly onChange: (minutes: number) => void;
}

// The choices, each a row; the chosen one ticked.
function Choices({
  selected,
  onPick,
}: {
  readonly selected: number;
  readonly onPick: (minutes: number) => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      {CHOICES.map((minutes) => {
        const name = minutes === 0 ? t('off') : t('sleepMinutes', { n: minutes });
        const on = minutes === selected;
        return (
          <Tap
            key={minutes}
            role="menuitemradio"
            checked={on}
            label={name}
            onPress={() => onPick(minutes)}
            // A remote starts on the length that runs.
            preferredFocus={on}
            style={[sl.item, on && sl.lit]}
            hoveredStyle={sl.lit}
            focusStyle={sl.lit}
          >
            <Text style={[sl.itemText, on && sl.chosen]}>{name}</Text>
            {on && (
              <Icon.check
                width={16}
                height={16}
                aria-hidden="true"
                style={{ display: 'block', color: color.ink }}
              />
            )}
          </Tap>
        );
      })}
    </>
  );
}

// The menu as it comes: drawn but not shown until it knows its own height, so it never
// stands somewhere first and jumps to its place; then it fades and grows in. Mounted anew
// for every opening, so each starts unmeasured.
function Pop({
  at,
  start,
  children,
}: {
  readonly at: Box;
  readonly start: boolean;
  readonly children: ReactNode;
}): ReactElement {
  const win = useWindowDimensions();
  const [height, setHeight] = useState<number | null>(null);
  const [shown] = useState(() => new Animated.Value(0));
  const measured = height !== null;
  useEffect(() => {
    if (!measured) return undefined;
    const run = Animated.timing(shown, {
      toValue: 1,
      duration: lessMotion() ? 0 : MS.fast,
      easing: CURVE.enter,
      useNativeDriver: true,
    });
    run.start();
    return () => run.stop();
  }, [measured, shown]);
  const grow = shown.interpolate({ inputRange: [0, 1], outputRange: [0.96, 1] });
  return (
    <Animated.View
      onLayout={(e: LayoutChangeEvent) => {
        if (!measured) setHeight(e.nativeEvent.layout.height);
      }}
      style={[
        sl.pop,
        place(at, start, win, height ?? 0),
        { opacity: shown, transform: [{ scale: grow }] },
      ]}
    >
      {children}
    </Animated.View>
  );
}

// The lengths to choose from, in a menu over the button. Escape, a tap outside or Tab
// closes it, and the focus goes back to the button.
export function SleepChoices({
  at,
  start,
  selected,
  trigger,
  onClose,
  onChange,
}: Props): ReactElement | null {
  const { t } = useI18n();
  const menu = useRef<Measured>(null);
  const open = at !== null;
  // On top once its window is up, so a remote's focus can land on it (ui/layerTop.ts).
  const [drawn, setDrawn] = useState(false);
  const layer = useLayerOpen(open && drawn);
  if (!open && drawn) setDrawn(false);
  const close = () => {
    onClose();
    focusButton(trigger.current);
  };
  useEscape(open, close);
  useEffect(() => {
    if (open) focusChecked(menu.current);
  }, [open]);
  // Mounted only while open: a Modal's host joins the page when it mounts, and one there
  // from before would be hidden with the rest of the page by a sheet it opens over.
  if (at === null) return null;
  return (
    <Modal
      visible
      transparent
      statusBarTranslucent
      navigationBarTranslucent
      animationType="none"
      onShow={() => {
        requestAnimationFrame(() => setDrawn(true));
      }}
      onRequestClose={close}
    >
      <Pressable aria-hidden style={sl.dim} onPress={close} {...tvSkip()} />
      <LayerId.Provider value={layer}>
        <Pop at={at} start={start}>
          <View ref={menu} role="menu" aria-label={t('sleepTimer')} {...menuKeyProps(close)}>
            <Choices
              selected={selected}
              onPick={(minutes) => {
                close();
                onChange(minutes);
              }}
            />
          </View>
        </Pop>
      </LayerId.Provider>
    </Modal>
  );
}
