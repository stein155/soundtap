// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type ReactNode, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { SheetModal } from '../../molecules/SheetModal';
import { exitDuration } from '../../molecules/SheetModal/exit';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { m } from './look';

function Row({
  icon,
  source,
  active = false,
  onPress,
  children,
}: {
  readonly icon: ReactNode;
  // A source's own colour, for the bar of the active row.
  readonly source?: string;
  readonly active?: boolean;
  readonly onPress: () => void;
  readonly children: string;
}): ReactElement {
  return (
    <Tap
      current={active}
      onPress={onPress}
      style={[m.row, active && { boxShadow: `inset 5px 0 0 ${source ?? color.ink}` }]}
      pressedStyle={m.pressed}
      focusStyle={m.inside}
    >
      <View style={[m.icon, !active && m.grey]}>{icon}</View>
      <Text style={[m.text, active && m.on]}>{children}</Text>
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

// The main pages the menu goes to, besides the start page (Just for You).
export type DrawerPage = 'spotify' | 'tunein' | 'mediaservers' | 'addSpeaker' | 'settings';

interface Props {
  readonly open: boolean;
  readonly onClose: () => void;
  // The main page showing: the start page unless a source or the settings are open.
  readonly at?: DrawerPage | undefined;
  readonly onRecent: () => void;
  readonly onSpotify: () => void;
  readonly onTuneIn: () => void;
  // The DLNA/UPnP servers on the network, a source like the others.
  readonly onMediaServers: () => void;
  // Putting SoundTap on another SoundTouch (design: Speaker toevoegen, as in Bose's own menu).
  readonly onAddSpeaker: () => void;
  readonly onSettings: () => void;
}

// The menu from the left: where else the app goes. Each row closes the menu, then goes; the
// home page is Just for You, so that row only goes back to it. A source's icon is grey
// until its row is the active one.
export function DrawerMenu({
  open,
  onClose,
  at,
  onRecent,
  onSpotify,
  onTuneIn,
  onMediaServers,
  onAddSpeaker,
  onSettings,
}: Props): ReactElement {
  const { t } = useI18n();
  // The drawer leaves first: a page swapped in under it, or a settings page opened over it,
  // cut across its slide. Only the latest pick goes: reopening the menu, or another row,
  // drops one still waiting.
  const pending = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => {
    if (open) clearTimeout(pending.current);
  }, [open]);
  useEffect(() => () => clearTimeout(pending.current), []);
  const go = (action: () => void) => {
    onClose();
    clearTimeout(pending.current);
    // As long as the drawer's exit (--dur-exit), and no wait with less motion.
    pending.current = setTimeout(action, exitDuration());
  };
  return (
    <SheetModal open={open} onClose={onClose} label={t('menu')} variant="drawer">
      <View role="navigation" style={m.menu}>
        <Row icon={<Icon.clock {...mark()} />} active={!at} onPress={() => go(onRecent)}>
          {t('justForYou')}
        </Row>
        <Row
          icon={<Icon.spotifyInMenu {...mark()} />}
          source="#1ed760"
          active={at === 'spotify'}
          onPress={() => go(onSpotify)}
        >
          Spotify
        </Row>
        <Row
          icon={<Icon.tuneinMark {...mark(36, 16)} />}
          source="#1c203c"
          active={at === 'tunein'}
          onPress={() => go(onTuneIn)}
        >
          TuneIn
        </Row>
        <Row
          icon={<Icon.folder {...mark()} />}
          active={at === 'mediaservers'}
          onPress={() => go(onMediaServers)}
        >
          {t('page_mediaservers')}
        </Row>
        <View role="separator" style={m.rule} />
        <Row
          icon={<Icon.speakerAdd {...mark()} />}
          active={at === 'addSpeaker'}
          onPress={() => go(onAddSpeaker)}
        >
          {t('addSpeaker')}
        </Row>
        <Row
          icon={<Icon.settings {...mark()} />}
          active={at === 'settings'}
          onPress={() => go(onSettings)}
        >
          {t('settings')}
        </Row>
      </View>
    </SheetModal>
  );
}
