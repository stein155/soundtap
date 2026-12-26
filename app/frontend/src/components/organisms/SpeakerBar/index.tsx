// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { ModelArt } from '../../molecules/ModelArt';
import { useDrawingDisc } from '../../molecules/ModelArt/disc';
import { useI18n, type TranslateFn } from '../../../lib/i18n';
import { describePlayback, type PlaybackView } from '../../../lib/playback';
import { groupName } from '../../../lib/rooms';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import { shownProgress, type UpdateRun } from '../../../hooks/updates';
import { useBreathe } from '../../../ui/motion';
import { Tap } from '../../../ui/Tap';
import { isTV } from '../../../ui/tv';
import { color, fade, safeBottomPad, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  wrap: { position: 'relative' },
  // On the page the bar stands off what scrolls above it: a line and a soft shadow.
  shadow: {
    boxShadow: '0 -1px 0 rgba(22, 24, 27, 0.14), 0 -8px 20px rgba(0, 0, 0, 0.06)',
  },
  // Under the player: above its blurred picture.
  raised: { zIndex: 1, flexShrink: 0 },
  bar: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    width: '100%',
    // The phone's home indicator sits in the lowest few pixels of its safe area: clear it,
    // without the whole safe area as an empty strip under the bar.
    height: safeBottomPad(64, 16),
    paddingTop: 0,
    paddingHorizontal: 12,
    paddingBottom: safeBottomPad(0, 16),
    backgroundColor: color.surface,
    cursor: 'pointer',
  },
  pressed: { backgroundColor: color.surface2 },
  avatar: {
    position: 'relative',
    width: 44,
    height: 44,
    borderRadius: 22,
    backgroundColor: color.surface2,
    alignItems: 'center',
    justifyContent: 'center',
    flexShrink: 0,
  },
  glyph: { width: 32, height: 32 },
  // How many speakers play along with this one.
  count: {
    position: 'absolute',
    right: -4,
    bottom: -2,
    minWidth: 22,
    height: 20,
    paddingHorizontal: 4,
    borderRadius: 999,
    borderWidth: 2,
    borderStyle: 'solid',
    borderColor: color.surface,
    backgroundColor: color.switchOn,
    alignItems: 'center',
    justifyContent: 'center',
  },
  countText: { ...weight(700), fontSize: 10, color: color.onAccent },
  text: { flexDirection: 'column', minWidth: 0, flexGrow: 1, flexShrink: 1, flexBasis: 0 },
  name: { ...weight(700), fontSize: 14, color: color.ink },
  sub: { ...weight(400), fontSize: 12, color: color.ink3 },
  // What it does, while its first answer is on its way: the line's shape in grey.
  subLoading: {
    width: '45%',
    height: 10,
    marginVertical: 3,
    borderRadius: 4,
    backgroundColor: color.surface3,
  },
  up: {
    width: 44,
    height: 44,
    marginRight: -12,
    alignItems: 'center',
    justifyContent: 'center',
  },
  vol: {
    position: 'absolute',
    top: 10,
    right: 12,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'pointer',
    ...fade,
  },
  volPressed: { opacity: 0.6 },
  // On a TV the bar stops short of the volume button: a remote's right moves only to what
  // lies wholly to the right, and the button lay inside the bar.
  tvWrap: { backgroundColor: color.surface },
  tvBar: { width: 'auto', marginRight: 68 },
  // A speaker that is updating: its controls wait until it is back.
  waiting: { opacity: 0.4, cursor: 'default' },
});

// "Updating… 42% done": a speaker's line while it updates.
export function updatingLine(update: UpdateRun, t: TranslateFn): string {
  const progress = shownProgress(update);
  return progress === null
    ? t('updatingShort')
    : `${t('updatingShort')} ${t('updatingProgress', { percent: progress })}`;
}

// On the page: what plays and how loud. Under the player, which already shows the volume:
// that it plays, and a sign that the bar opens the speakers. A paused station or phone, or a
// silent speaker, does not play: its line says so as it is ("Paused · Jazz24", "Silent").
function playingLine(lead: Room, view: PlaybackView, withVolume: boolean, t: TranslateFn): string {
  if (!lead.now || lead.now.standby) return t('standby');
  if (withVolume) return `${view.status} · ${t('volumeLevel', { n: lead.volume })}`;
  const quiet = view.paused || view.artwork.kind === 'speaker';
  return quiet ? view.status : t('playingWhat', { name: view.status });
}

// The speaker's drawing, with how many more play along in its group.
function Avatar({
  model,
  members,
}: {
  readonly model: string;
  readonly members: number;
}): ReactElement {
  const lift = useDrawingDisc();
  return (
    <View style={[s.avatar, lift]}>
      <View style={s.glyph}>
        <ModelArt model={model} />
      </View>
      {members > 0 && (
        <View style={s.count}>
          <Text style={s.countText}>+{members}</Text>
        </View>
      )}
    </View>
  );
}

// What the speaker is doing, or its shape in grey while its first answer is on its way.
function SpeakerLine({
  waiting,
  status,
}: {
  readonly waiting: boolean;
  readonly status: string;
}): ReactElement {
  const breathe = useBreathe(1800);
  if (waiting) return <Animated.View aria-hidden style={[s.subLoading, breathe]} />;
  return (
    <Text numberOfLines={1} style={s.sub}>
      {status}
    </Text>
  );
}

// A TV's bar, beside its volume button (s.tvBar).
function tvLayout(volume: boolean) {
  const tv = isTV() && volume;
  return { wrap: tv && s.tvWrap, bar: tv && s.tvBar };
}

// The speaker you are controlling: its drawing, its name (a group's names), what it is
// doing, and whether it is muted. Opens the speaker's card.
export function SpeakerBar({
  lead,
  members,
  update = null,
  unreachable = false,
  waiting = false,
  onPress,
  onVolume,
  shadow = false,
  raised = false,
}: {
  readonly lead: Room;
  readonly members: Room[];
  // The speaker's update while the page follows it: the line says so, the volume waits.
  readonly update?: UpdateRun | null | undefined;
  // The speaker does not answer: the line says so instead of its last known state.
  readonly unreachable?: boolean | undefined;
  // Its first answer is on its way (a room just picked): its line waits in grey rather
  // than say what was seen of it before.
  readonly waiting?: boolean | undefined;
  readonly onPress: () => void;
  // Opens the volume panel from the icon; without it the icon only shows the state.
  readonly onVolume?: (() => void) | undefined;
  // In the dock, over what scrolls on the page.
  readonly shadow?: boolean | undefined;
  // Under the player, over its picture.
  readonly raised?: boolean | undefined;
}): ReactElement {
  const { t } = useI18n();
  const view = describePlayback(lead.now, t, speakerArg(lead));
  const name = groupName(lead, members);
  let status = playingLine(lead, view, !!onVolume, t);
  if (unreachable) status = t('offline');
  if (update) status = updatingLine(update, t);
  const Volume = lead.volume === 0 ? Icon.mute : Icon.volume;
  const tv = tvLayout(!!onVolume);
  return (
    <View testID="spkbar-wrap" style={[s.wrap, shadow && s.shadow, raised && s.raised, tv.wrap]}>
      <Tap
        testID="spkbar"
        // All it shows, its line too (what plays, offline, updating), as a screen reader's name.
        label={[`${t('speaker')}: ${name}`, waiting ? '' : status].filter(Boolean).join(', ')}
        onPress={onPress}
        style={[s.bar, tv.bar]}
        pressedStyle={s.pressed}
      >
        <Avatar model={lead.model} members={members.length} />
        <View style={s.text}>
          <Text numberOfLines={1} style={s.name}>
            {name}
          </Text>
          <SpeakerLine waiting={waiting} status={status} />
        </View>
        {!onVolume && (
          <View style={s.up}>
            <Icon.chevronUp
              width={18}
              height={18}
              strokeWidth={2}
              style={{ display: 'block', color: color.ink3 }}
            />
          </View>
        )}
      </Tap>
      {onVolume && (
        <Tap
          label={t('volumeOf', { name })}
          onPress={onVolume}
          disabled={!!update}
          style={[s.vol, !!update && s.waiting]}
          pressedStyle={s.volPressed}
        >
          <Volume width={20} height={20} style={{ display: 'block', color: color.ink }} />
        </Tap>
      )}
    </View>
  );
}
