// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import type { SubPageAction } from '../../../hooks/useSubPage';
import { WindowControls } from '../../../shell/WindowControls';
import { Tap } from '../../../ui/Tap';
import { useTitleBar } from '../../../ui/windowTop';
import {
  asDiv,
  color,
  ellipsis,
  inheritFont,
  noWrap,
  safeTop,
  insetTop,
  weight,
} from '../../../ui/tokens';

// The bar every full-screen page shares (settings, speakers, search): back chevron on the
// left when there is a level to go up to, the page's title in the middle, and a plain X on
// the right. A page has no large title of its own below it (docs/decisions/0142).
const s = StyleSheet.create({
  header: {
    ...asDiv,
    position: 'relative',
    flexShrink: 0,
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: safeTop(56),
    paddingTop: insetTop,
    paddingHorizontal: 6,
    backgroundColor: color.surface,
  },
  side: { ...asDiv, width: 44, flexShrink: 0, flexDirection: 'row', alignItems: 'center' },
  wide: { width: 88 },
  end: { justifyContent: 'flex-end' },
  // Room for the window's buttons beside the bar's own (WindowControls).
  grow: { width: 'auto', minWidth: 44 },
  field: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    paddingLeft: 16,
    paddingRight: 4,
  },
  titles: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    alignItems: 'center',
    gap: 2,
  },
  button: {
    ...asDiv,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'pointer',
  },
  off: { opacity: 0.4, cursor: 'default' },
  headline: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    maxWidth: '100%',
    fontSize: 15,
    ...weight(700),
    letterSpacing: 0.5,
    color: color.ink,
    textAlign: 'center',
  },
});

const glyph = { display: 'block', color: color.ink } as const;

export interface HeaderProps {
  readonly field?: ReactNode | undefined;
  readonly headline?: ReactNode;
  readonly back?: (() => void) | undefined;
  readonly backLabel: string;
  readonly exit?: (() => void) | undefined;
  readonly action?: SubPageAction | undefined;
}

// The bar's middle: the page's title.
function HeaderTitle({ headline }: Pick<HeaderProps, 'headline'>) {
  return (
    <View style={s.titles}>
      <Text numberOfLines={1} role="heading" aria-level={2} style={s.headline}>
        {headline}
      </Text>
    </View>
  );
}

// Back, title and X; a field takes the place of the title and its X steps back.
export function SheetHeader({
  field,
  headline,
  back,
  backLabel,
  exit,
  action,
}: HeaderProps): ReactElement {
  const { t } = useI18n();
  const hasField = Boolean(field);
  const Glyph = action && !hasField ? Icon[action.icon] : null;
  const wide = Glyph !== null && s.wide;
  // At the window's top in the desktop app the bar is its title bar too (shell/chrome.ts).
  const { drag, buttons } = useTitleBar();
  return (
    <View role="banner" {...drag} style={s.header}>
      {hasField ? (
        <View style={s.field}>{field}</View>
      ) : (
        <>
          <View style={[s.side, wide]}>
            {back && (
              <Tap label={backLabel} onPress={back} style={s.button}>
                <Icon.back width={22} height={22} strokeWidth={2} style={glyph} />
              </Tap>
            )}
          </View>
          <HeaderTitle headline={headline} />
        </>
      )}
      <View style={[s.side, s.end, wide, buttons && s.grow]}>
        {action && Glyph && (
          <Tap
            label={action.label}
            onPress={action.onPress}
            disabled={action.disabled}
            style={[s.button, action.disabled === true && s.off]}
          >
            <Glyph width={22} height={22} style={glyph} />
          </Tap>
        )}
        {exit && (
          <Tap label={t('close')} onPress={hasField ? (back ?? exit) : exit} style={s.button}>
            <Icon.close width={22} height={22} strokeWidth={2} style={glyph} />
          </Tap>
        )}
        {buttons && <WindowControls />}
      </View>
    </View>
  );
}
