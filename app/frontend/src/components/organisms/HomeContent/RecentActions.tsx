// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactNode, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Grip } from '../../atoms/Grip';
import { Icon } from '../../atoms/Icon';
import { Art, artLook } from '../../molecules/Art';
import { SheetModal } from '../../molecules/SheetModal';
import { useI18n } from '../../../lib/i18n';
import { logoURL } from '../../../lib/artwork';
import { recentSpotifyName } from '../../../lib/spotify';
import { timeAgo, type RecentItem } from '../../../lib/recent';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { glyph, rl } from './look';

const SERVICE: Record<string, string> = { TUNEIN: 'TuneIn', SPOTIFY: 'Spotify' };

// The quiet line under a recent entry: when it last played and on which service.
export function recentLine(item: RecentItem, lang: string): string {
  return [timeAgo(item.stoppedAt, lang), SERVICE[item.source]].filter(Boolean).join(' · ');
}

export const serviceName = (item: RecentItem): string => SERVICE[item.source] ?? '';

export interface RecentActionsProps {
  // The entry the sheet is for; null closes it.
  readonly item: RecentItem | null;
  readonly speaker: string;
  readonly onClose: () => void;
  readonly onPlay: (item: RecentItem) => void;
  // Holds the entry on its way to a preset; left out while there is no room to store it on.
  readonly onHold?: ((item: RecentItem) => void) | undefined;
  readonly onRemove: (item: RecentItem) => void;
}

function Action({
  icon,
  danger,
  more,
  onPress,
  children,
}: {
  readonly icon: (c: string) => ReactNode;
  readonly danger?: boolean;
  readonly more?: boolean;
  readonly onPress: () => void;
  readonly children: string;
}): ReactElement {
  const ink = danger === true ? color.danger : color.ink;
  return (
    <Tap onPress={onPress} style={rl.action} pressedStyle={rl.pressed} focusStyle={rl.inside}>
      {icon(ink)}
      <Text style={[rl.actionText, danger === true && rl.danger]}>{children}</Text>
      {more === true && <Icon.chevron aria-hidden="true" {...glyph(18, color.ink3)} />}
    </Tap>
  );
}

// What can be done with one recently played entry, in a sheet from the bottom: play it
// again, put it on a preset, or take it off the list.
export function RecentActions({
  item,
  speaker,
  onClose,
  onPlay,
  onHold,
  onRemove,
}: RecentActionsProps): ReactElement {
  const { t, lang } = useI18n();
  // The entry stays drawn while the sheet slides away.
  const [shown, setShown] = useState(item);
  if (item && item !== shown) setShown(item);
  const name = shown ? recentSpotifyName(shown.spotifyUri, shown.name, t) : '';
  return (
    <SheetModal open={!!item} onClose={onClose} label={name} frame="actions">
      {(close) =>
        shown && (
          <>
            <Grip />
            <View style={rl.head}>
              <Art
                src={logoURL({ logo: shown.art, tuneInId: shown.tuneInId }, speaker)}
                name={name}
                look={artLook.row}
              />
              <View style={rl.headText}>
                <Text numberOfLines={1} role="heading" aria-level={2} style={rl.title}>
                  {name}
                </Text>
                <Text style={rl.sub}>{recentLine(shown, lang)}</Text>
              </View>
              <Tap label={t('close')} onPress={close} style={rl.close} pressedStyle={rl.dim}>
                <Icon.close {...glyph(22, color.ink)} />
              </Tap>
            </View>
            <View style={rl.actions}>
              <Action
                icon={(c) => <Icon.play {...glyph(22, c)} />}
                onPress={() => {
                  close();
                  onPlay(shown);
                }}
              >
                {t('play')}
              </Action>
              {onHold && (
                <Action
                  icon={(c) => <Icon.presets {...glyph(22, c)} />}
                  more
                  onPress={() => {
                    close();
                    onHold(shown);
                  }}
                >
                  {t('presetPut')}
                </Action>
              )}
              <Action
                icon={(c) => <Icon.trash {...glyph(22, c)} />}
                danger
                onPress={() => {
                  close();
                  onRemove(shown);
                }}
              >
                {t('recentRemove')}
              </Action>
            </View>
          </>
        )
      }
    </SheetModal>
  );
}
