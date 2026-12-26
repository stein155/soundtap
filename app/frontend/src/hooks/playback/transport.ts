// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { pauseKey, setPaused, setPower, skipKey, skipSpotify, stopPlayback } from '../../lib/api';
import { phonePlayer } from '../../lib/playback';
import { stationOf } from '../../lib/rooms';
import { FLIP_HOLD_MS } from '../speaker/play';
import type { PlaybackContext } from './context';

const STOP_SETTLE_MS = 1000;

export interface Transports {
  stop: () => Promise<void>;
  transport: () => Promise<void>;
  skip: (dir: 'previous' | 'next') => Promise<void>;
  power: (on: boolean) => Promise<void>;
}

// Stop, pause, skip and power for the selected group.
export function transports(c: PlaybackContext): Transports {
  const { live, speaker, lead, roomsState, leadFailed } = c;

  const stop = async () => {
    live.stopOptimistic();
    const ok = await stopPlayback(speaker).then(
      () => true,
      (err: unknown) => {
        leadFailed(err);
        return false;
      }
    );
    if (ok) {
      setTimeout(live.refreshNowPlaying, STOP_SETTLE_MS);
      return;
    }
    // Nothing stopped: show what the speaker really plays, not the idle we promised.
    live.releaseStopHold();
    void live.refreshNowPlaying();
  };

  // The selected group's transport button: pause/resume Spotify, a podcast or a phone's
  // player on Bluetooth, otherwise stop.
  const transport = async () => {
    const station = stationOf(lead?.now ?? null);
    // A podcast and a phone's player pause through the speaker's own keys.
    const keys = phonePlayer(lead?.now) || station?.podcast === true;
    if (station?.spotify !== true && !keys) {
      await stop();
      return;
    }
    // The glyph follows the room's state, so flip it at once (the stop below does the
    // same) and ignore a repeat tap until the request settles. The selected room shows
    // the live speaker once it has answered, the polled rooms before: both flip.
    const key = `${speaker}|transport`;
    const was = lead?.now;
    if (!lead || !was || !c.begin(key)) return;
    const paused = was.playStatus === 'PAUSE_STATE';
    const playStatus = paused ? 'PLAY_STATE' : 'PAUSE_STATE';
    const undo = live.flipPlayStatus(playStatus);
    roomsState.patch(lead.id, { now: { ...was, playStatus } });
    await (keys ? pauseKey : setPaused)(!paused, speaker).catch((err: unknown) => {
      undo();
      roomsState.patch(lead.id, { now: was });
      leadFailed(err);
    });
    c.settle(key);
    // A player that ignored the key (a phone on Bluetooth) says nothing new: once the shown
    // state stops holding, read what it really does.
    setTimeout(() => {
      void live.refreshNowPlaying();
    }, FLIP_HOLD_MS + 500);
  };

  const skip = async (dir: 'previous' | 'next') => {
    const send = stationOf(lead?.now ?? null)?.spotify === true ? skipSpotify : skipKey;
    await send(dir, speaker).catch(leadFailed);
    void live.refreshNowPlaying();
  };

  const power = async (on: boolean) => {
    if (!on) live.stopOptimistic();
    await setPower(on, speaker).catch(leadFailed);
    live.nudge();
  };

  return { stop, transport, skip, power };
}
