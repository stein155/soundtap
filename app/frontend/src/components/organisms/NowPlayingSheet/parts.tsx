// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useRef, useState, type ReactNode, type ReactElement } from 'react';
import { Text, View, type StyleProp, type ViewStyle } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { TransportGlyph } from '../../molecules/TransportGlyph';
import { useI18n } from '../../../lib/i18n';
import {
  setSpotifyLiked,
  setSpotifyRepeat,
  setSpotifyShuffle,
  spotifyLiked,
  spotifyModes,
  type SpotifyModes,
  type SpotifyRepeat,
} from '../../../lib/api/playback';
import { setUPnPRepeat, setUPnPShuffle, upnpModes } from '../../../lib/api/upnp';
import type { NowPlaying } from '../../../lib/types';
import { sourceName, type PlaybackView, type Transport } from '../../../lib/playback';
import { usePageVisible } from '../../../hooks/usePageVisible';
import { Tap } from '../../../ui/Tap';
import { useDesktop } from '../../../ui/useDesktop';
import { np } from './look';

// The top bar's glyphs: 22 px, white.
const GLYPH = { width: 22, height: 22, style: { display: 'block', color: '#fff' } } as const;
const white = (size: number) =>
  ({ width: size, height: size, style: { display: 'block', color: '#fff' } }) as const;

interface TopBarProps {
  readonly view: PlaybackView;
  // The speaker or group that plays, after the source.
  readonly name: string;
  readonly onClose: () => void;
  readonly onPresets: () => void;
}

// Close, the source and where it plays, and the way to the presets.
export function TopBar({ view, name, onClose, onPresets }: TopBarProps): ReactElement {
  const { t } = useI18n();
  const desktop = useDesktop();
  return (
    <View style={[np.top, desktop && np.topBelow]}>
      <Tap label={t('close')} onPress={onClose} style={np.topButton} pressedStyle={np.dim}>
        <Icon.chevronDown {...GLYPH} />
      </Tap>
      <Text numberOfLines={1} role="heading" aria-level={2} style={np.source}>
        {sourceName(view, t)} · {name}
      </Text>
      <Tap label={t('yourStations')} onPress={onPresets} style={np.topButton} pressedStyle={np.dim}>
        <Icon.presets {...GLYPH} />
      </Tap>
    </View>
  );
}

interface TransportProps {
  readonly action: Transport;
  readonly label: string;
  // An input (AUX, Bluetooth without a player on the phone) plays from outside: no play or stop.
  readonly canControl: boolean;
  // Previous and next track: Spotify's, a media server folder's or a phone's on Bluetooth.
  readonly skips: boolean;
  // They move within what plays instead: 15 seconds back and 30 ahead, in a podcast.
  readonly jumps?: boolean;
  readonly onPress: () => void;
  readonly onSkip: (dir: 'previous' | 'next') => void;
  // Shuffle and repeat of what has them, as the outer two buttons (ModesFor).
  readonly modes?: TransportModes | null | undefined;
}

const seconds = (n: number) => (
  <View aria-hidden style={np.jump}>
    <Text style={np.jumpText}>{n}</Text>
  </View>
);
const SKIPS = {
  previous: { label: 'prevTrack', glyph: <Icon.skipPrev {...white(28)} /> },
  next: { label: 'nextTrack', glyph: <Icon.skipNext {...white(28)} /> },
} as const;
// How far the speaker's keys move a podcast (internal/podcasts Ahead and Back).
const JUMPS = {
  previous: {
    label: 'podBack',
    glyph: (
      <View style={np.jumpBox}>
        <Icon.jumpBack {...white(52)} />
        {seconds(15)}
      </View>
    ),
  },
  next: {
    label: 'podAhead',
    glyph: (
      <View style={np.jumpBox}>
        <Icon.jumpAhead {...white(52)} />
        {seconds(30)}
      </View>
    ),
  },
} as const;

// The big play/stop with the skips beside it, on what can skip, and shuffle and repeat on
// the outside for what has them.
export function TransportControls({
  action,
  label,
  canControl,
  skips,
  jumps = false,
  onPress,
  onSkip,
  modes,
}: TransportProps): ReactElement {
  const { t } = useI18n();
  const skip = [np.skip, modes && np.skipNarrow];
  const ends = jumps ? JUMPS : SKIPS;
  return (
    <View testID="np-ctl" style={[np.controls, modes && np.withModes]}>
      {modes?.shuffle}
      {skips && (
        <Tap
          label={t(ends.previous.label)}
          onPress={() => onSkip('previous')}
          style={skip}
          pressedStyle={np.dim}
        >
          {ends.previous.glyph}
        </Tap>
      )}
      {canControl && (
        <Tap label={label} onPress={onPress} style={np.big} pressedStyle={np.bigPressed}>
          <TransportGlyph action={action} size={40} color="#111" />
        </Tap>
      )}
      {skips && (
        <Tap
          label={t(ends.next.label)}
          onPress={() => onSkip('next')}
          style={skip}
          pressedStyle={np.dim}
        >
          {ends.next.glyph}
        </Tap>
      )}
      {modes?.repeat}
    </View>
  );
}

// A toggle of now playing (like, shuffle, repeat): dimmed while off, and a dot under it
// while on, so on does not lean on the contrast alone.
function ModeButton({
  label,
  on,
  onPress,
  style,
  children,
}: {
  readonly label: string;
  readonly on: boolean;
  readonly onPress: () => void;
  readonly style?: StyleProp<ViewStyle>;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <Tap label={label} pressed={on} onPress={onPress} style={[np.mode, on && np.modeOn, style]}>
      {children}
      {on && <View style={np.dot} />}
    </Tap>
  );
}

const NEXT_REPEAT: Record<SpotifyRepeat, SpotifyRepeat> = {
  off: 'context',
  context: 'track',
  track: 'off',
};
// A phone can change these too, and the speaker sends no event for it.
const MODES_POLL_MS = 5000;

// The + of Stockholm: what plays goes in Liked Songs, a second tap takes it out again.
// Hidden for what cannot be liked. A tap that fails goes back. Beside the title.
export function LikeButton({
  speaker,
  track,
}: {
  readonly speaker?: string | undefined;
  readonly track?: string | undefined;
}): ReactElement | null {
  const { t } = useI18n();
  const [state, setState] = useState({ available: false, liked: false });
  // Read again for every track: whether it is liked is the track's.
  useEffect(() => {
    let stale = false;
    spotifyLiked(speaker).then(
      (s) => {
        if (!stale) setState(s);
      },
      () => undefined
    );
    return () => {
      stale = true;
    };
  }, [speaker, track]);
  if (!state.available) return null;
  const toggle = (on: boolean) => {
    setState((s) => ({ ...s, liked: on }));
    setSpotifyLiked(on, speaker).catch(() => setState((s) => ({ ...s, liked: !on })));
  };
  return (
    <ModeButton
      label={t('spotifyLiked')}
      on={state.liked}
      onPress={() => toggle(!state.liked)}
      style={np.like}
    >
      {state.liked ? <Icon.check {...white(26)} /> : <Icon.plus {...white(26)} />}
    </ModeButton>
  );
}

interface ModesApi {
  read: (speaker?: string) => Promise<SpotifyModes>;
  shuffle: (on: boolean, speaker?: string) => Promise<unknown>;
  repeat: (mode: SpotifyRepeat, speaker?: string) => Promise<unknown>;
}

const SPOTIFY_MODES: ModesApi = {
  read: spotifyModes,
  shuffle: setSpotifyShuffle,
  repeat: setSpotifyRepeat,
};
// A media-server folder's shuffle and repeat, as stock's queue had them.
const FOLDER_MODES: ModesApi = { read: upnpModes, shuffle: setUPnPShuffle, repeat: setUPnPRepeat };

// Shuffle and repeat as two buttons, for the transport row to put on its outside.
export interface TransportModes {
  readonly shuffle: ReactElement;
  readonly repeat: ReactElement;
}

// The shuffle and repeat of what plays, Spotify's or a media-server folder's, handed to
// children to place; null for what has none (radio, an input).
export function ModesFor({
  now,
  speaker,
  children,
}: {
  readonly now?: NowPlaying | null | undefined;
  readonly speaker?: string | undefined;
  readonly children: (modes: TransportModes | null) => ReactNode;
}): ReactElement {
  let api: ModesApi | null = null;
  if (now?.source === 'SPOTIFY') api = SPOTIFY_MODES;
  else if (now?.source === 'UPNP' && now.canSkip === true) api = FOLDER_MODES;
  if (!api) return <>{children(null)}</>;
  // Another source starts from its own state, not the last one's.
  return <ModeButtons key={now?.source} speaker={speaker} api={api} render={children} />;
}

// Shuffle and repeat. Repeat steps through off, everything and this track.
function ModeButtons({
  speaker,
  api,
  render,
}: {
  readonly speaker?: string | undefined;
  readonly api: ModesApi;
  readonly render: (modes: TransportModes) => ReactNode;
}) {
  const { t } = useI18n();
  const [modes, setModes] = useState<SpotifyModes>({ shuffle: false, repeat: 'off' });
  // A tap moves this on: a poll that left before it must not put the old state back.
  const taps = useRef(0);
  // Not asked while the page is hidden; read again the moment it shows.
  const visible = usePageVisible();
  const load = useCallback(() => {
    const tapsThen = taps.current;
    api.read(speaker).then(
      (m) => {
        if (tapsThen === taps.current) setModes(m);
      },
      () => undefined
    );
  }, [speaker, api]);
  useEffect(() => {
    if (!visible) return undefined;
    taps.current += 1; // an answer for the speaker before does not count either
    load();
    const id = setInterval(load, MODES_POLL_MS);
    return () => clearInterval(id);
  }, [load, visible]);
  const settled = () => {
    taps.current += 1;
    load();
  };
  const shuffle = (on: boolean) => {
    taps.current += 1;
    setModes((m) => ({ ...m, shuffle: on }));
    api.shuffle(on, speaker).then(settled, settled);
  };
  const repeat = () => {
    const mode = NEXT_REPEAT[modes.repeat];
    taps.current += 1;
    setModes((m) => ({ ...m, repeat: mode }));
    api.repeat(mode, speaker).then(settled, settled);
  };
  const repeatsTrack = modes.repeat === 'track';
  const buttons: TransportModes = {
    shuffle: (
      <ModeButton label={t('shuffle')} on={modes.shuffle} onPress={() => shuffle(!modes.shuffle)}>
        <Icon.shuffle {...white(26)} />
      </ModeButton>
    ),
    repeat: (
      <ModeButton
        label={repeatsTrack ? t('repeatTrack') : t('repeat')}
        on={modes.repeat !== 'off'}
        onPress={repeat}
      >
        {repeatsTrack ? <Icon.repeatTrack {...white(26)} /> : <Icon.repeat {...white(26)} />}
      </ModeButton>
    ),
  };
  return <>{render(buttons)}</>;
}
