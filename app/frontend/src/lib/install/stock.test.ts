// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import {
  clockRight,
  feedBoards,
  installable,
  parseClock,
  parseInfo,
  parseUpdate,
  untestedBoards,
} from './stock';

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

// The three models of ADR 0146, told apart by the network chip /info names.
describe('the models SoundTap has not run on yet', () => {
  const info = (type: string, moduleType?: string) => {
    const chip = moduleType === undefined ? '' : `<moduleType>${moduleType}</moduleType>`;
    const speaker = parseInfo(
      `<info deviceID="A0F6FD000030"><name>Zolder</name><type>${type}</type>${chip}</info>`
    );
    if (speaker === null) throw new Error('not read');
    return speaker;
  };

  it.each([
    ['SoundTouch 20', 'sm2', ['0x093B']],
    ['SoundTouch 30', 'sm2', ['0x093C']],
    ['SoundTouch 30', 'scm', ['0x0924']],
    ['SoundTouch 30', undefined, ['0x0924', '0x093C']],
  ])('marks a %s with module %s', (type, moduleType, boards) => {
    const speaker = info(type, moduleType);
    expect(speaker).toMatchObject({ untested: true });
    expect(installable(speaker)).toBe(true);
    expect(untestedBoards(speaker)).toEqual(boards);
  });

  it.each([
    ['SoundTouch 10', 'sm2'],
    ['SoundTouch 20', 'scm'],
    ['SoundTouch 20', undefined],
    ['SoundTouch 300', 'sm2'],
    ['SoundTouch Wireless Link Adapter', undefined],
  ])('says nothing about a %s with module %s', (type, moduleType) => {
    const speaker = info(type, moduleType);
    expect(speaker.untested).toBeUndefined();
    expect(installable(speaker)).toBe(true);
    expect(untestedBoards(speaker)).toEqual([]);
  });

  it.each(['SoundTouch Portable', 'SoundTouch SA-5', 'SoundTouch Wireless Adapter', ''])(
    'offers nothing for "%s"',
    (type) => {
      expect(installable(info(type, 'sm2'))).toBe(false);
    }
  );

  it('reads the speakers a feed is for', () => {
    expect(
      feedBoards(
        '<INDEX REVISION="1"><DEVICE ID="0x0920" PRODUCTNAME="a"><HARDWARE/></DEVICE><DEVICE PRODUCTNAME="b" ID="0x093c"/></INDEX>'
      )
    ).toEqual(['0x0920', '0x093C']);
    expect(feedBoards('<html>not a feed</html>')).toEqual([]);
  });
});
