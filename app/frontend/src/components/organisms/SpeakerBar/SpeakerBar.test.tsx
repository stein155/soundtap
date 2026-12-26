// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { renderWithI18n } from '../../../test/render';
import { nowPlaying, room } from '../../../hooks/testFixtures';
import { SpeakerBar } from '.';

// Under the player the bar has no volume button, and its line says what plays.
const line = (now: ReturnType<typeof nowPlaying>) =>
  renderWithI18n(<SpeakerBar lead={room({ now })} members={[]} onPress={vi.fn()} />).getByRole(
    'button',
    { name: /^Speaker: Kitchen/u }
  );

describe('SpeakerBar', () => {
  // A screen reader read only "Speaker: Kitchen": not what it plays, nor that it was offline
  // or updating. Its name now holds all the bar shows.
  it('names its button with its line too', () => {
    const now = nowPlaying({ source: 'TUNEIN', stationName: 'Jazz24', playStatus: 'PLAY_STATE' });
    expect(line(now)).toHaveAccessibleName('Speaker: Kitchen, Playing Jazz24');
  });

  it('says what plays', () => {
    const now = nowPlaying({ source: 'TUNEIN', stationName: 'Jazz24', playStatus: 'PLAY_STATE' });
    expect(line(now)).toHaveTextContent('Playing Jazz24');
  });

  // Paused is not playing: the line says it is paused, not "Playing Paused · ...".
  it('says a paused track is paused', () => {
    const now = nowPlaying({
      source: 'SPOTIFY',
      stationName: 'Track',
      track: 'Track',
      playStatus: 'PAUSE_STATE',
    });
    const bar = line(now);
    expect(bar).toHaveTextContent('Paused · Track');
    expect(bar).not.toHaveTextContent('Playing');
  });

  it('says a paused phone on Bluetooth is paused', () => {
    const now = nowPlaying({
      source: 'BLUETOOTH',
      track: 'Song',
      canSkip: true,
      playStatus: 'PAUSE_STATE',
    });
    const bar = line(now);
    expect(bar).toHaveTextContent('Paused · Song');
    expect(bar).not.toHaveTextContent('Playing');
  });

  it('says an input plays', () => {
    expect(line(nowPlaying({ source: 'AUX', stationName: 'AUX' }))).toHaveTextContent(
      'Playing AUX'
    );
  });

  it('says a phone on Bluetooth plays', () => {
    const phone = nowPlaying({
      source: 'BLUETOOTH',
      track: 'Song',
      canSkip: true,
      playStatus: 'PLAY_STATE',
    });
    expect(line(phone)).toHaveTextContent('Playing Song');
  });

  // On the page the bar has a volume button, and its line says what plays and how loud.
  it('says on the page that a paused phone is paused, with its volume', () => {
    const now = nowPlaying({
      source: 'BLUETOOTH',
      track: 'Song',
      canSkip: true,
      playStatus: 'PAUSE_STATE',
    });
    const page = renderWithI18n(
      <SpeakerBar lead={room({ now })} members={[]} onPress={vi.fn()} onVolume={vi.fn()} />
    );
    expect(page.container).toHaveTextContent('Paused · Song · volume 20');
  });

  it('says a speaker that is on but plays nothing is silent', () => {
    const now = nowPlaying({ source: 'TUNEIN', playStatus: 'STOP_STATE' });
    const bar = line(now);
    expect(bar).toHaveTextContent('Silent');
    expect(bar).not.toHaveTextContent('Playing');
  });
});
