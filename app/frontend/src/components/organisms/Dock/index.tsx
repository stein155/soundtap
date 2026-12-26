// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { RingColour } from '../../../ui/ring';
import { Tap } from '../../../ui/Tap';
import {
  asDiv,
  color,
  docked,
  ellipsis,
  inheritFont,
  noWrap,
  radiusSm,
  textShade,
  weight,
} from '../../../ui/tokens';
import { Spinner } from '../../atoms/Spinner';
import { Icon } from '../../atoms/Icon';
import { Blur, PlayArt, artLook } from '../../molecules/Art';
import { BarLoading } from '../../molecules/SheetLoading';
import { TransportGlyph } from '../../molecules/TransportGlyph';
import { useI18n } from '../../../lib/i18n';
import {
  artSrc,
  controllable,
  describePlayback,
  failText,
  sourceLine,
  type PlaybackView,
} from '../../../lib/playback';
import { groupName, roomOn } from '../../../lib/rooms';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import type { UpdateRun } from '../../../hooks/updates';
import { SpeakerBar, updatingLine } from '../SpeakerBar';

const s = StyleSheet.create({
  dock: {
    ...asDiv,
    ...docked,
    flexDirection: 'column',
    zIndex: 5,
  },
  // What plays, on its own artwork blurred and darkened.
  mini: {
    ...asDiv,
    position: 'relative',
    flexDirection: 'row',
    alignItems: 'center',
    height: 62,
    width: '100%',
    overflow: 'hidden',
  },
  open: {
    ...asDiv,
    position: 'relative',
    zIndex: 1,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    height: '100%',
    paddingLeft: 12,
    cursor: 'pointer',
  },
  waiting: {
    ...asDiv,
    width: 44,
    height: 44,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radiusSm,
    backgroundColor: color.logoPlate,
  },
  text: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  title: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    fontSize: 14,
    ...weight(700),
    color: '#fff',
    ...textShade(1, 6, 0.4),
  },
  line: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    fontSize: 12,
    ...weight(400),
    color: '#fff',
    opacity: 0.85,
    ...textShade(1, 6, 0.4),
  },
  control: {
    ...asDiv,
    position: 'relative',
    zIndex: 1,
    flexShrink: 0,
    width: 44,
    height: 44,
    marginHorizontal: 12,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    cursor: 'pointer',
  },
  dim: { opacity: 0.6 },
  // Nothing plays: an invitation to pick something.
  idle: {
    ...asDiv,
    position: 'relative',
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    height: 64,
    width: '100%',
    overflow: 'hidden',
    paddingLeft: 16,
    paddingRight: 12,
    backgroundColor: color.surface2,
    cursor: 'pointer',
  },
  idlePressed: { backgroundColor: color.surface3 },
  off: { opacity: 0.4, cursor: 'default' },
  idleText: {
    ...inheritFont,
    fontSize: 14,
    ...weight(400),
    letterSpacing: -0.1,
    color: color.ink3,
  },
  badge: {
    ...asDiv,
    width: 28,
    height: 28,
    borderRadius: 999,
    borderWidth: 1.5,
    borderStyle: 'solid',
    borderColor: color.ink3,
    alignItems: 'center',
    justifyContent: 'center',
  },
});

interface Props {
  readonly lead: Room;
  readonly members: Room[];
  readonly starting: boolean;
  // The speaker's first answer is on its way (a room just picked): the bars wait in grey
  // rather than show what was seen of it before.
  readonly waiting?: boolean | undefined;
  // The speaker stopped answering: what it last said it played is no longer known.
  readonly unreachable: boolean;
  // The speaker's update while the page follows it: its controls wait meanwhile.
  readonly update?: UpdateRun | null | undefined;
  // Floats over the dock: the way back to an update screen that was closed.
  readonly notice?: ReactNode;
  readonly onTransport: () => void;
  // The player, full screen.
  readonly onPlayer: () => void;
  // The presets, to pick something to play.
  readonly onChoose: () => void;
  // The speaker's card.
  readonly onSpeaker: () => void;
  readonly onVolume: () => void;
}

// Nothing plays: the bar asks for something to play.
function ChooseSomething({
  off,
  onPress,
}: {
  readonly off: boolean;
  readonly onPress: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <Tap
      disabled={off}
      onPress={onPress}
      style={[s.idle, off && s.off]}
      pressedStyle={s.idlePressed}
    >
      <View style={s.badge}>
        <Icon.play width={11} height={11} style={{ display: 'block', color: color.ink3 }} />
      </View>
      <Text style={s.idleText}>{t('chooseSomething')}</Text>
    </Tap>
  );
}

// What plays, on its own artwork blurred, tap for the full player; a station, or a phone's
// player on Bluetooth, has its transport button beside it.
function MiniPlayer({
  view,
  name,
  line,
  starting,
  off,
  onPlayer,
  onTransport,
}: {
  readonly view: PlaybackView;
  readonly name: string;
  readonly line: string;
  readonly starting: boolean;
  // The transport waits: the speaker does not answer, or it updates.
  readonly off: boolean;
  readonly onPlayer: () => void;
  readonly onTransport: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <RingColour.Provider value="#fff">
      <View style={s.mini}>
        <Blur src={artSrc(view)} tint="rgba(0, 0, 0, 0.5)" />
        <Tap
          // All it shows, its second line too, as a screen reader's name.
          label={[t('openPlayer', { name: view.title }), line].filter(Boolean).join(', ')}
          onPress={onPlayer}
          style={s.open}
        >
          {starting ? (
            <View style={s.waiting}>
              <Spinner />
            </View>
          ) : (
            <PlayArt artwork={view.artwork} name={view.title} look={artLook.mini} />
          )}
          <View style={s.text}>
            <Text numberOfLines={1} style={s.title}>
              {view.title}
            </Text>
            <Text numberOfLines={1} style={s.line}>
              {line}
            </Text>
          </View>
        </Tap>
        {controllable(view) && (
          <Tap
            label={`${t(view.transport)} · ${name}`}
            disabled={off}
            onPress={onTransport}
            style={[s.control, off && s.off]}
            pressedStyle={s.dim}
          >
            <TransportGlyph action={view.transport} size={24} color="#fff" />
          </Tap>
        )}
      </View>
    </RingColour.Provider>
  );
}

// What the selected room plays, as a bar (tap for the full player) with its transport
// button, or an invitation to pick something; and under it the speaker bar.
export function Dock({
  lead,
  members,
  starting,
  waiting = false,
  unreachable,
  update = null,
  notice,
  onTransport,
  onPlayer,
  onChoose,
  onSpeaker,
  onVolume,
}: Props): ReactElement {
  const { t } = useI18n();
  const view = describePlayback(lead.now, t, speakerArg(lead));
  let miniLine = failText(lead.now, t) ?? sourceLine(view, t);
  if (starting) miniLine = t('connecting');
  if (unreachable) miniLine = t('offline');
  if (update) miniLine = updatingLine(update, t);
  let now = <ChooseSomething off={!!update} onPress={onChoose} />;
  if (roomOn(lead))
    now = (
      <MiniPlayer
        view={view}
        name={groupName(lead, members)}
        line={miniLine}
        starting={starting}
        off={unreachable || !!update}
        onPlayer={onPlayer}
        onTransport={onTransport}
      />
    );
  return (
    <View testID="dock" role="contentinfo" style={s.dock}>
      {notice}
      {waiting ? <BarLoading /> : now}
      <SpeakerBar
        lead={lead}
        members={members}
        update={update}
        unreachable={unreachable}
        waiting={waiting}
        onPress={onSpeaker}
        onVolume={onVolume}
        shadow
      />
    </View>
  );
}
