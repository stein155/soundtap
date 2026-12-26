// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement, type ReactNode } from 'react';
import { Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { ChosenEdge } from '../../../ui/ChosenEdge';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { m } from './look';

// The main pages the menu goes to, besides the start page (Just for You).
export type DrawerPage =
  'spotify' | 'tunein' | 'podcasts' | 'mediaservers' | 'addSpeaker' | 'settings';

export interface NavTargets {
  // The main page showing: the start page unless a source or the settings are open.
  readonly at?: DrawerPage | undefined;
  readonly onRecent: () => void;
  readonly onSpotify: () => void;
  readonly onTuneIn: () => void;
  readonly onPodcasts: () => void;
  // The DLNA/UPnP servers on the network, a source like the others.
  readonly onMediaServers: () => void;
  // Putting SoundTap on another SoundTouch (design: Speaker toevoegen, as in Bose's own menu).
  readonly onAddSpeaker: () => void;
  readonly onSettings: () => void;
}

// A name beside a rail's icon, in the app's ink, while the pointer or the keyboard's focus
// is on it, or for a moment after a finger holds it (a touch screen has no pointer). The
// button carries the name as its label as well, so nothing hangs on this.
const TIP_HELD_MS = 1500;

function Tooltip({ children }: { readonly children: string }): ReactElement {
  return (
    <View aria-hidden style={m.tip}>
      <View style={m.tipArrow} />
      <View style={m.tipBox}>
        <Text numberOfLines={1} style={m.tipText}>
          {children}
        </Text>
      </View>
    </View>
  );
}

// The drawer's rows (60 px), the sidebar's (48 px, design: UiWide*) and the rail's icons.
export type NavVariant = 'drawer' | 'sidebar' | 'rail';

function Row({
  icon,
  source,
  active = false,
  variant,
  onPress,
  children,
}: {
  readonly icon: ReactNode;
  // A source's own colour, for the bar of the active row.
  readonly source?: string;
  readonly active?: boolean;
  readonly variant: NavVariant;
  readonly onPress: () => void;
  readonly children: string;
}): ReactElement {
  const compact = variant === 'rail';
  const [held, setHeld] = useState(false);
  useEffect(() => {
    if (!held) return undefined;
    const done = setTimeout(() => setHeld(false), TIP_HELD_MS);
    return () => clearTimeout(done);
  }, [held]);
  const fixed = variant !== 'drawer';
  const bar = active && { boxShadow: `inset ${fixed ? 4 : 5}px 0 0 ${source ?? color.ink}` };
  return (
    <Tap
      current={active}
      label={compact ? children : undefined}
      onPress={onPress}
      onLongPress={compact ? () => setHeld(true) : undefined}
      style={[
        m.row,
        variant === 'sidebar' && m.sideRow,
        compact && m.railRow,
        active && m.active,
        active && fixed && m.fixedOn,
        bar,
      ]}
      pressedStyle={m.pressed}
      hoveredStyle={fixed ? m.hovered : undefined}
      focusStyle={m.inside}
      // A TV lights the whole row, the rail's too (ui/tvFocus).
      tvFocus="row"
    >
      {({ hovered, focused }) => (
        <>
          {active && <ChosenEdge />}
          <View style={[m.icon, !active && m.grey]}>{icon}</View>
          {compact ? (
            (hovered || focused || held) && <Tooltip>{children}</Tooltip>
          ) : (
            <Text style={[m.text, active && m.on]}>{children}</Text>
          )}
        </>
      )}
    </Tap>
  );
}

// An icon drawn in the row's own ink, 22 px square unless it says otherwise.
const mark = (width = 22, height = 22) =>
  ({
    width,
    height,
    style: {
      display: 'block',
      color: color.ink,
    },
  }) as const;

const runNow = (action: () => void): void => {
  action();
};

function PodcastsRow(row: {
  readonly variant: NavVariant;
  readonly active: boolean;
  readonly onPress: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <Row {...row} icon={<Icon.podcast {...mark()} />}>
      {t('podTitle')}
    </Row>
  );
}

// The menu's rows: in the drawer and the sidebar with their names, in the rail as icons whose
// name shows beside them. pick runs a row's action: the drawer first leaves.
export function NavList({
  at,
  variant = 'drawer',
  pick = runNow,
  onRecent,
  onSpotify,
  onTuneIn,
  onPodcasts,
  onMediaServers,
  onAddSpeaker,
  onSettings,
}: NavTargets & {
  readonly variant?: NavVariant;
  readonly pick?: (action: () => void) => void;
}): ReactElement {
  const { t } = useI18n();
  const row = { variant };
  return (
    <>
      <Row {...row} icon={<Icon.clock {...mark()} />} active={!at} onPress={() => pick(onRecent)}>
        {t('justForYou')}
      </Row>
      <Row
        {...row}
        icon={
          at === 'spotify' ? <Icon.spotifyInMenu {...mark()} /> : <Icon.spotifyGrey {...mark()} />
        }
        source="#1ed760"
        active={at === 'spotify'}
        onPress={() => pick(onSpotify)}
      >
        Spotify
      </Row>
      <Row
        {...row}
        icon={<Icon.tuneinMark {...mark(36, 16)} />}
        source="#1c203c"
        active={at === 'tunein'}
        onPress={() => pick(onTuneIn)}
      >
        TuneIn
      </Row>
      <PodcastsRow {...row} active={at === 'podcasts'} onPress={() => pick(onPodcasts)} />
      <Row
        {...row}
        icon={<Icon.folder {...mark()} />}
        active={at === 'mediaservers'}
        onPress={() => pick(onMediaServers)}
      >
        {t('page_mediaservers')}
      </Row>
      <View
        role="separator"
        style={[m.rule, variant === 'sidebar' && m.sideRule, variant === 'rail' && m.railRule]}
      />
      <Row
        {...row}
        icon={<Icon.speakerAdd {...mark()} />}
        active={at === 'addSpeaker'}
        onPress={() => pick(onAddSpeaker)}
      >
        {t('addSpeaker')}
      </Row>
      <Row
        {...row}
        icon={<Icon.settings {...mark()} />}
        active={at === 'settings'}
        onPress={() => pick(onSettings)}
      >
        {t('settings')}
      </Row>
    </>
  );
}
