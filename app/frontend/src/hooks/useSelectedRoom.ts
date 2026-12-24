// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useMemo, useRef, useState } from 'react';
import { keepRooms, useRooms, speakerArg, type Room, type RoomsState } from './useRooms';
import { useSpeaker, type SpeakerLive } from './useSpeaker';
import { followDevice, rememberedDevice, setTargetDevice } from '../lib/base';
import { roomOn, sourceOf } from '../lib/rooms';
import type { NowPlaying, Player } from '../lib/types';

// A paused room shows paused; otherwise playing once the speaker plays, else buffering.
function shownStatus(reported: NowPlaying | null, player: Player): string {
  if (reported?.playStatus === 'PAUSE_STATE') return 'PAUSE_STATE';
  return player.status === 'playing' ? 'PLAY_STATE' : 'BUFFERING_STATE';
}

// The selected room's now-playing as the room cards read it, built from the live
// speaker state: the optimistic station while one is starting, then the speaker's own.
function liveNowPlaying(raw: NowPlaying | null, player: Player): NowPlaying {
  const { station } = player;
  const reported = raw && !raw.standby ? raw : null;
  if (station) {
    // What is starting is not from where the speaker still is: its buttons are its own.
    const source = station.source || reported?.source || 'TUNEIN';
    const same = reported?.source === source && !!reported.podcast === !!station.podcast;
    return {
      ...reported,
      standby: false,
      source,
      podcast: station.podcast,
      canSkip: same && reported.canSkip === true,
      stationName: station.name,
      art: station.art,
      tuneInId: station.tuneInId,
      track: station.track,
      artist: station.artist,
      playStatus: shownStatus(reported, player),
    };
  }
  if (reported && sourceOf(reported) !== 'wifi') return reported;
  return reported ? { ...reported, playStatus: 'STOP_STATE' } : { standby: true };
}

// Whether the live speaker has said what it plays yet, or a tap put a station on screen.
export function heardFrom(live: Pick<SpeakerLive, 'nowPlaying' | 'player'>): boolean {
  return live.nowPlaying !== null || live.player.station !== null;
}

// The selected speaker's first answer is still on its way (a cold start, a room just
// picked): what the page shows of it would be what was seen of it before, or nothing.
export function waitingFor(live: Pick<SpeakerLive, 'loading' | 'nowPlaying' | 'player'>): boolean {
  return live.loading && !heardFrom(live);
}

// A grouped room plays on its leader.
function leaderOf(rooms: Room[], room: Room): Room {
  return (room.linkedTo && rooms.find((r) => r.id === room.linkedTo)) || room;
}

// How long that choice waits for every speaker to say whether it plays.
const FIRST_LOOK_MS = 2000;

// The room to show while none is chosen, or the chosen one is away: one that plays, else the
// first by name. '' until that can be told.
function standInOf(rooms: Room[], waited: boolean): string {
  const online = rooms.filter((r) => r.online);
  if (!waited && online.some((r) => r.now === null)) return '';
  return (online.find(roomOn) ?? online[0])?.id ?? '';
}

// The room this browser drives, by id: the one chosen last. While that speaker is offline
// another stands in for it, and the choice stays for when it is back; a browser that never
// chose keeps the first stand-in as its choice.
function useChosenRoom({ rooms, loaded }: RoomsState): [string, (room: Room) => void] {
  const [chosen, setChosen] = useState(rememberedDevice);
  const [standIn, setStandIn] = useState('');
  const [waited, setWaited] = useState(false);
  const online = (id: string) => rooms.some((r) => r.id === id && r.online);
  const away = loaded && !online(chosen);

  useEffect(() => {
    if (!away) return undefined;
    const timer = setTimeout(() => setWaited(true), FIRST_LOOK_MS);
    return () => clearTimeout(timer);
  }, [away]);

  let next = '';
  if (away) next = online(standIn) ? standIn : standInOf(rooms, waited);
  if (next !== standIn) setStandIn(next);
  const choose = (room: Room) => {
    setTargetDevice(speakerArg(room));
    setChosen(room.id);
  };
  const first = speakerArg({ id: next });
  if (chosen === '' && first !== '') setChosen(first);
  useEffect(() => {
    if (rememberedDevice() === '') setTargetDevice(speakerArg({ id: chosen }));
  }, [chosen]);
  return [next || chosen, choose];
}

export interface SelectedRoom {
  rooms: Room[];
  lead: Room | null;
  members: Room[];
  speaker: string;
  live: SpeakerLive;
  roomsState: RoomsState;
  select: (id: string) => void;
}

// Every room, and the one this browser looks at. Playback lives on a group's leader, so
// the selected room is always a leader; it is followed live (useSpeaker, over SSE) while
// the others are polled (useRooms). The choice is kept per browser.
export function useSelectedRoom(): SelectedRoom {
  const [leadId, setLeadId] = useState<string | null>(null);
  const roomsState = useRooms(leadId);
  const polled = roomsState.rooms;
  const [roomId, choose] = useChosenRoom(roomsState);
  const room = polled.find((r) => r.id === roomId);
  const lead = room && leaderOf(polled, room);
  const leadKey = lead?.id ?? null;
  const speaker = lead ? speakerArg(lead) : roomId;
  // useRooms needs the lead before it can resolve it; keep it one render behind.
  if (leadKey !== leadId) setLeadId(leadKey);
  useEffect(() => followDevice(speaker), [speaker]);

  const live = useSpeaker(speaker);

  const now = useMemo(
    () => liveNowPlaying(live.nowPlaying, live.player),
    [live.nowPlaying, live.player]
  );
  // The room that stops being followed live goes back to the polls, whose last reading of
  // it predates the selection (often idle). Hand it what it showed live until a poll lands.
  const { patch } = roomsState;
  const shown = useRef<{ id: string | null; now: NowPlaying; volume: number } | null>(null);
  useEffect(() => {
    const prev = shown.current;
    if (prev?.id && prev.id !== leadKey) patch(prev.id, { now: prev.now, volume: prev.volume });
    shown.current = { id: leadKey, now, volume: live.volume };
  });

  // Until the live speaker first answers, the lead shows what this browser last saw of
  // it (a cold start, a room switch) rather than standby at a made-up volume.
  const heard = heardFrom(live);
  const rooms: Room[] = polled.map((r) =>
    r.id === lead?.id && heard ? { ...r, now, volume: live.volume } : r
  );
  const snapshot = roomsState.loaded && heard ? rooms : null;
  useEffect(() => {
    if (snapshot) keepRooms(snapshot);
  });
  const leadRoom = rooms.find((r) => r.id === lead?.id) ?? null;

  const select = (id: string) => {
    const picked = rooms.find((r) => r.id === id);
    if (picked) choose(leaderOf(rooms, picked));
  };

  return {
    rooms,
    lead: leadRoom,
    members: leadRoom ? rooms.filter((r) => r.linkedTo === leadRoom.id) : [],
    speaker,
    live,
    roomsState,
    select,
  };
}
