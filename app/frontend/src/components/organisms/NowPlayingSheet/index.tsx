// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { Spinner } from '../../atoms/Spinner';
import { WashedBlur, PlayArt, artLook } from '../../molecules/Art';
import { SheetModal } from '../../molecules/SheetModal';
import { SleepMenu } from '../../molecules/SleepMenu';
import { VolumeSlider } from '../../molecules/VolumeSlider';
import { SpeakerBar } from '../SpeakerBar';
import { useI18n } from '../../../lib/i18n';
import {
  artSrc,
  controllable,
  describePlayback,
  detailLine,
  eyebrowOf,
  failText,
  type PlaybackView,
} from '../../../lib/playback';
import { PODCAST } from '../../../lib/podcastRef';
import { groupName, roomOn } from '../../../lib/rooms';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import type { SleepTimer } from '../../../hooks/useSleepTimer';
import { LikeButton, ModesFor, TopBar, TransportControls } from './parts';
import { useMoves, type Moves } from './moves';
import { ArtFrame, TrackTime } from './TrackTime';
import { np } from './look';
import { mark } from '../../../ui/mark';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';

const average = (rooms: Room[]) =>
  Math.round(rooms.reduce((sum, r) => sum + r.volume, 0) / rooms.length);

interface Props {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly lead: Room;
  readonly members: Room[];
  readonly starting: boolean;
  readonly sleepTimer: SleepTimer;
  readonly onTransport: () => void;
  // The previous and next track, or 15 seconds back and 30 ahead in a podcast.
  readonly onSkip: (dir: 'previous' | 'next') => Promise<void>;
  // Nothing plays: start the room's first preset (or ask for a station).
  readonly onStart: () => void;
  readonly onSleep: (minutes: number) => void;
  readonly onVolume: (volume: number) => void;
  // Without it the speaker icon is only a picture (a group has no single level to mute).
  readonly onMute?: (() => void) | undefined;
  readonly onPresets: () => void;
  readonly onSpeaker: () => void;
  // Who plays along: the group sheet.
  readonly onGroup: () => void;
}

// Now playing, full screen and without scrolling: what plays over its own blurred picture,
// the artwork with how far the track is, the transport with shuffle and repeat outside it,
// the volume (a group's moves every speaker by the same step), the sleep timer and the
// speaker bar.
// What plays, in words: a station that names its song shows the station small above, the
// song as the title and the artist under it, as the design has it; anything else keeps its
// title and second line.
// A long name (a symphony's movement, a station's whole sentence of song text) is cut short,
// so the artwork and the controls under it stay on the screen. `whole` keeps the second line
// whole: why a station did not start.
const TITLE_LINES = 2;
const LINE_LINES = 2;

function Titles({
  eyebrow,
  title,
  track,
  artist,
  line,
  whole = false,
}: {
  readonly eyebrow: string;
  readonly title: string;
  readonly track?: string | undefined;
  readonly artist?: string | undefined;
  readonly line: string;
  readonly whole?: boolean;
}) {
  const lines = whole ? undefined : LINE_LINES;
  if (!track) {
    return (
      <>
        <Text role="heading" aria-level={2} numberOfLines={TITLE_LINES} style={np.title}>
          {title}
        </Text>
        <Text {...paragraph} numberOfLines={lines} style={np.line}>
          {line}
        </Text>
      </>
    );
  }
  return (
    <>
      {eyebrow !== '' && (
        <Text {...paragraph} numberOfLines={1} style={np.eyebrow}>
          {eyebrow}
        </Text>
      )}
      <Text role="heading" aria-level={2} numberOfLines={TITLE_LINES} style={np.title}>
        {track}
      </Text>
      {Boolean(artist) && (
        <Text {...paragraph} numberOfLines={lines} style={np.line}>
          {artist}
        </Text>
      )}
    </>
  );
}

// The artwork, with how far the track is for what plays from a service or station (an
// input has no track).
// While the speaker connects or buffers, the cover dims under a turning ring, as Stockholm's.
function Buffering(): ReactElement {
  return (
    <View testID="np-buffering" style={np.buffering}>
      <Spinner big light />
    </View>
  );
}

function Cover({
  lead,
  view,
  starting,
  moves,
}: {
  readonly lead: Room;
  readonly view: PlaybackView;
  readonly starting: boolean;
  readonly moves: Moves;
}) {
  const { t } = useI18n();
  const { track = '', playStatus = '', podcast } = lead.now ?? {};
  const art = (
    <>
      <PlayArt artwork={view.artwork} name={view.title} look={artLook.nowPlaying} />
      {starting && <Buffering />}
    </>
  );
  if (view.artwork.kind !== 'station') return <ArtFrame>{art}</ArtFrame>;
  return (
    <TrackTime
      speaker={speakerArg(lead)}
      playing={playStatus === 'PLAY_STATE'}
      track={podcast?.episode || track}
      readKey={`${playStatus}|${moves.done}`}
      moved={moves.ms}
      label={t(podcast ? 'podPosition' : 'trackPosition')}
    >
      {art}
    </TrackTime>
  );
}

// Under the volume: the sleep timer and the group as pills.
function Extras({ sleep, onGroup }: { readonly sleep: ReactNode; readonly onGroup: () => void }) {
  const { t } = useI18n();
  return (
    <View style={np.pills}>
      {sleep}
      <Tap onPress={onGroup} style={np.pill} pressedStyle={np.dim}>
        <Icon.group width={16} height={16} style={{ display: 'block', color: '#fff' }} />
        <Text style={np.pillText}>{t('group')}</Text>
      </Tap>
    </View>
  );
}

// The titles of what plays, or of a station that did not start: its name small above,
// that it does not work, and why (design: Zender lukt niet).
function NowTitles({
  lead,
  view,
  starting,
  track,
}: {
  readonly lead: Room;
  readonly view: PlaybackView;
  readonly starting: boolean;
  readonly track: string | undefined;
}): ReactElement {
  const { t } = useI18n();
  const failed = roomOn(lead) && view.artwork.kind === 'station' ? failText(lead.now, t) : null;
  if (failed !== null && !starting)
    return (
      <Titles
        eyebrow={view.title}
        title={view.title}
        track={t('stationFailed')}
        artist={failed}
        line=""
        whole
      />
    );
  return (
    <Titles
      eyebrow={eyebrowOf(lead.now, view)}
      title={view.title}
      track={starting ? '' : track}
      artist={lead.now?.artist}
      line={starting ? t('connecting') : detailLine(view, t)}
    />
  );
}

export function NowPlayingSheet({
  open,
  onClose,
  lead,
  members,
  starting,
  sleepTimer,
  onSkip,
  ...cb
}: Props): ReactElement {
  const { t } = useI18n();
  const view = describePlayback(lead.now, t, speakerArg(lead));
  const name = groupName(lead, members);
  const group = [lead, ...members];
  const on = roomOn(lead);
  // An input (AUX, Bluetooth without a player on the phone) plays from outside; this page
  // can only start and stop radio.
  const canControl = controllable(view) || !on;
  const action = on ? view.transport : 'play';
  const skips = on && view.skips;
  const jumps = on && view.source === PODCAST;
  const [moves, move] = useMoves(onSkip);
  const track = on && view.artwork.kind === 'station' ? lead.now?.track?.trim() : '';
  return (
    <SheetModal
      open={open}
      onClose={onClose}
      label={`${t('playingIn')} ${name}`}
      variant="full"
      frame="player"
    >
      {(close) => (
        <>
          <WashedBlur src={artSrc(view)} />
          <TopBar view={view} name={name} onClose={close} onPresets={cb.onPresets} />
          <View testID="np-body" {...mark('np-body')} style={np.body}>
            {on && <Cover lead={lead} view={view} starting={starting} moves={moves} />}
            <View style={np.head}>
              <View style={np.titles}>
                <NowTitles lead={lead} view={view} starting={starting} track={track} />
              </View>
              {on && lead.now?.source === 'SPOTIFY' && (
                <LikeButton speaker={speakerArg(lead)} track={lead.now.track} />
              )}
            </View>
            <ModesFor now={on ? lead.now : null} speaker={speakerArg(lead)}>
              {(modes) => (
                <TransportControls
                  action={action}
                  label={`${t(action)} · ${name}`}
                  canControl={canControl}
                  skips={skips}
                  jumps={jumps}
                  onPress={on ? cb.onTransport : cb.onStart}
                  onSkip={(dir) => {
                    void (jumps ? move : onSkip)(dir);
                  }}
                  modes={modes}
                />
              )}
            </ModesFor>
            <VolumeSlider
              light
              showValue
              label={group.length > 1 ? t('grpVolume') : t('volume')}
              value={average(group)}
              onChange={cb.onVolume}
              onMute={cb.onMute}
            />
            <Extras
              sleep={<SleepMenu light timer={sleepTimer} onChange={cb.onSleep} />}
              onGroup={cb.onGroup}
            />
          </View>
          <SpeakerBar lead={lead} members={members} onPress={cb.onSpeaker} raised />
        </>
      )}
    </SheetModal>
  );
}
