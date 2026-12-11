// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { clockRight, parseClock, parseInfo, parseUpdate } from './stock';

describe('parseUpdate', () => {
  it('reads every way Bose names the state', () => {
    expect(
      parseUpdate('<r><state>DOWNLOADING</state><percentComplete>7</percentComplete></r>')
    ).toEqual({
      state: 'downloading',
      percent: 7,
    });
    expect(parseUpdate('<swUpdateQueryResponse state="installing" percentComplete="55"/>')).toEqual(
      {
        state: 'installing',
        percent: 55,
      }
    );
    expect(parseUpdate('<r><state value="COMPLETED"/></r>')).toEqual({
      state: 'completed',
      percent: 0,
    });
  });

  it('is null for a reply that is not Bose', () => {
    expect(parseUpdate('<html>not Bose</html>')).toBeNull();
  });
});

describe('parseInfo and the clock', () => {
  it('reads the name, model and id', () => {
    expect(
      parseInfo(
        '<info deviceID="AABBCCDDEEFF"><name>Keuken</name><type>SoundTouch 20</type></info>'
      )
    ).toEqual({ name: 'Keuken', type: 'SoundTouch 20', deviceID: 'AABBCCDDEEFF' });
  });

  it('takes a clock within five minutes as right', () => {
    const now = 1_800_000_000_000;
    expect(parseClock('<clockTime utcTime="1800000100"/>')).toBe(1800000100);
    expect(clockRight(1800000100, now)).toBe(true);
    expect(clockRight(1436140800, now)).toBe(false);
  });
});
