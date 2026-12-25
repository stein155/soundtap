// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { renderWithI18n } from '../../../test/render';
import { Member } from './Member';

describe('Member', () => {
  // The line under an output's name can say what to do ("switch on to play there"). Cut off
  // after a few words on a phone, in German or Finnish before the first verb, it could not
  // be read at all.
  it('lets the line under the name run onto a second line', () => {
    const view = renderWithI18n(
      <Member
        picture={null}
        name="Zolderradio"
        note="At a new address: switch on to play there"
        member={false}
        first
        onToggle={() => undefined}
        volume={20}
      />
    );
    const line = view.getByText('At a new address: switch on to play there');
    expect(getComputedStyle(line).whiteSpace).toBe('normal');
  });
});
