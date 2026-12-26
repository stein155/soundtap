// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { EqualizerBars } from '../../atoms/EqualizerBars';
import { Icon } from '../../atoms/Icon';
import { Spinner } from '../../atoms/Spinner';
import { Art, artLook } from '../../molecules/Art';
import { SheetEmpty } from '../../molecules/SheetEmpty';
import { useAfterRow } from '../../molecules/SetMenu';
import { useI18n } from '../../../lib/i18n';
import type { RowState } from '../../../lib/station';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import type { ReadState } from '../../../hooks/usePodcasts';
import { pc } from './look';

// The button at the end of an episode: it plays it, and from then on shows that it does. It
// stays the same button, so the keyboard, the remote and a screen reader keep their place.
function End({
  state,
  title,
  onPress,
}: {
  readonly state: RowState;
  readonly title: string;
  readonly onPress: () => void;
}): ReactElement {
  const { t } = useI18n();
  const label = {
    idle: t('playWhat', { name: title }),
    starting: t('connectingWhat', { name: title }),
    playing: t('playingWhat', { name: title }),
  }[state];
  return (
    <Tap
      label={label}
      busy={state === 'starting'}
      onPress={onPress}
      style={pc.play}
      pressedStyle={pc.pressed}
    >
      {state === 'idle' && (
        <Icon.play width={20} height={20} style={{ display: 'block', color: color.ink }} />
      )}
      {state === 'starting' && <Spinner small />}
      {state === 'playing' && <EqualizerBars />}
    </Tap>
  );
}

// An episode among those of other shows, with its cover: the row opens its show, the
// button plays it. A show's own page lists its episodes as ListRow.
export function EpisodeRow({
  title,
  show,
  facts,
  cover,
  part = null,
  state,
  onOpen,
  onPlay,
  onPlaying,
}: {
  readonly title: string;
  // Under the title: the show's name, cut short when it must, then what the episode is
  // (its day and length, or what is left of it), never cut.
  readonly show: string;
  readonly facts: string;
  // The picture and the show's name.
  readonly cover: { src: string; name: string };
  // How far it is, from 0 to 1.
  readonly part?: number | null;
  readonly state: RowState;
  // What the row itself does while the episode is not on, when that is not to play.
  readonly onOpen?: (() => void) | undefined;
  readonly onPlay: () => void;
  // Opens now playing, for the episode that is on: playing it again would do nothing.
  readonly onPlaying: () => void;
}): ReactElement {
  const press = state === 'idle' ? onPlay : onPlaying;
  const after = useAfterRow();
  return (
    <View style={[pc.row, after && pc.after, state !== 'idle' && pc.active]}>
      <Tap
        onPress={state === 'idle' ? (onOpen ?? onPlay) : onPlaying}
        style={pc.open}
        hoveredStyle={pc.hovered}
        pressedStyle={pc.pressed}
      >
        <Art src={cover.src} name={cover.name} look={artLook.episode} />
        <View style={pc.text}>
          <Text numberOfLines={1} style={pc.title}>
            {title}
          </Text>
          <View style={pc.subLine}>
            <Text numberOfLines={1} style={pc.sub}>
              {show}
            </Text>
            {facts !== '' && (
              <Text style={[pc.sub, pc.facts]}>{show === '' ? facts : ` · ${facts}`}</Text>
            )}
          </View>
          {part !== null && (
            <View aria-hidden style={pc.track}>
              <View style={[pc.part, { width: `${Math.round(part * 100)}%` }]} />
            </View>
          )}
        </View>
      </Tap>
      <End state={state} title={title} onPress={press} />
    </View>
  );
}

// A list that could not be read, among others that were.
export function Missed({ onRetry }: { readonly onRetry: () => void }): ReactElement {
  const { t } = useI18n();
  return (
    <View style={[pc.white, pc.inset, pc.missed]}>
      <Text {...paragraph} style={pc.missedText}>
        {t('podFailed')}
      </Text>
      <Button small variant="ghost" onPress={onRetry}>
        {t('reconnect')}
      </Button>
    </View>
  );
}

// Why there is nothing to show: no answer, or a speaker from before podcasts.
export function Unread({
  state,
  onRetry,
}: {
  readonly state: ReadState;
  readonly onRetry: () => void;
}): ReactElement {
  const { t } = useI18n();
  if (state === 'old')
    return (
      <SheetEmpty icon="podcast" title={t('podTitle')}>
        {t('podNeedsUpdate')}
      </SheetEmpty>
    );
  return (
    <SheetEmpty
      icon="wifiOff"
      title={t('podTitle')}
      action={
        <Button variant="stockholm" onPress={onRetry}>
          {t('reconnect')}
        </Button>
      }
    >
      {t('podFailed')}
    </SheetEmpty>
  );
}
