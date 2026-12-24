// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { WindowControls } from '../../../shell/WindowControls';
import { useTitleBar } from '../../../ui/windowTop';
import { Tap } from '../../../ui/Tap';
import { useNav } from '../../../ui/useNav';
import { color, fade, insetTop, safeTop, weight } from '../../../ui/tokens';

interface Props {
  readonly onMenu: () => void;
  // Left out on a page the presets have no part in (Speaker toevoegen).
  readonly onPresets?: (() => void) | undefined;
  // What the page shows; left out, the start page, and null for a title alone.
  readonly icon?: IconName | null | undefined;
  // The icon as TuneIn's logo in a small badge of its own colours (the search's title).
  readonly badge?: boolean | undefined;
  readonly title?: string | undefined;
  // One level up, in place of the menu.
  readonly onBack?: (() => void) | undefined;
  // A search field in a strip under the bar; the back chevron then leaves the search.
  readonly field?: ReactNode | undefined;
  readonly onCloseField?: (() => void) | undefined;
}

const s = StyleSheet.create({
  top: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    // A long name ends before the icons, also at 320 px.
    gap: 8,
    height: safeTop(56),
    paddingTop: insetTop,
    paddingHorizontal: 6,
    backgroundColor: color.surface,
    flexShrink: 0,
  },
  btn: {
    flexShrink: 0,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 22,
    cursor: 'pointer',
    ...fade,
  },
  pressed: { opacity: 0.6 },
  // Where a button was (the menu, with it beside the page, or the presets): keeps the title
  // in the middle.
  room: { flexShrink: 0, width: 44, height: 44 },
  end: { flexDirection: 'row', alignItems: 'center', justifyContent: 'flex-end', flexShrink: 0 },
  // In a wide window both ends take half the room left, so the title stays in the middle
  // with the window's buttons at the right too.
  half: { flexGrow: 1, flexBasis: 0, minWidth: 44 },
  brand: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    margin: 0,
    minWidth: 0,
  },
  title: {
    ...weight(700),
    fontSize: 14,
    color: color.ink,
  },
  badge: {
    height: 18,
    paddingHorizontal: 4,
    borderRadius: 3,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: '#1c203c',
  },
  field: {
    flexShrink: 0,
    paddingTop: 0,
    paddingHorizontal: 16,
    paddingBottom: 12,
    backgroundColor: color.surface,
  },
});

// The bar's buttons draw their icons at 22px with round caps and joins.
const BAR_ICON = {
  width: 22,
  height: 22,
  strokeLinecap: 'round',
  strokeLinejoin: 'round',
  style: { display: 'block', color: color.ink },
} as const;

function BarButton({
  label,
  onPress,
  children,
}: {
  readonly label: string;
  readonly onPress: (() => void) | undefined;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <Tap label={label} onPress={onPress} style={s.btn} pressedStyle={s.pressed}>
      {children}
    </Tap>
  );
}

// What the page shows, before its title: an 18px icon, or TuneIn's logo in its badge.
function BrandIcon({ name, badge }: { readonly name: IconName; readonly badge: boolean }) {
  const Drawing = Icon[name];
  if (badge) {
    return (
      <View aria-hidden style={s.badge}>
        <Drawing width={30} height={13} style={{ display: 'block', color: '#63d3c6' }} />
      </View>
    );
  }
  // TuneIn's logo is a wide word: where other services show a square icon it runs wider.
  const wide = name === 'tuneinMark';
  return (
    <Drawing
      width={wide ? 36 : 18}
      height={wide ? 16 : 18}
      style={{ display: 'block', flex: 'none', color: color.ink }}
    />
  );
}

// The end of the bar: the presets, and the window's buttons where the bar is its title bar.
function BarEnd({
  half,
  onPresets,
}: Pick<Props, 'onPresets'> & { readonly half: boolean }): ReactElement {
  const { t } = useI18n();
  const { buttons } = useTitleBar();
  return (
    <View style={[s.end, half && s.half]}>
      {onPresets ? (
        <BarButton label={t('yourStations')} onPress={onPresets}>
          <Icon.presets {...BAR_ICON} />
        </BarButton>
      ) : (
        <View style={s.room} />
      )}
      {buttons && <WindowControls />}
    </View>
  );
}

// The bar above every main page, as in Stockholm: the menu, what the page shows, the presets.
// With the menu beside the page (ui/useNav.ts) its button goes; in the desktop app the bar
// is the window's title bar too, which moves the window and holds its buttons.
export function TopBar({
  onMenu,
  onPresets,
  icon,
  badge = false,
  title,
  onBack,
  field,
  onCloseField,
}: Props): ReactElement {
  const { t } = useI18n();
  const { drag } = useTitleBar();
  // Every field passed is an element; nothing (undefined, null, false) means no field.
  const hasField = field !== undefined && field !== null && field !== false;
  const back = hasField ? onCloseField : onBack;
  const drawer = useNav() === 'drawer';
  const bar = (
    <View role="banner" {...drag} style={s.top}>
      {back && (
        <BarButton label={t('back')} onPress={back}>
          <Icon.back {...BAR_ICON} />
        </BarButton>
      )}
      {!back && drawer && (
        <BarButton label={t('menu')} onPress={onMenu}>
          <Icon.menu {...BAR_ICON} />
        </BarButton>
      )}
      {!back && !drawer && <View style={[s.room, s.half]} />}
      <View role="heading" aria-level={1} style={s.brand}>
        {icon !== null && <BrandIcon name={icon ?? 'clock'} badge={badge} />}
        <Text numberOfLines={1} style={s.title}>
          {title ?? t('justForYou')}
        </Text>
      </View>
      <BarEnd half={!drawer} onPresets={onPresets} />
    </View>
  );
  if (!hasField) return bar;
  return (
    <>
      {bar}
      <View style={s.field}>{field}</View>
    </>
  );
}
