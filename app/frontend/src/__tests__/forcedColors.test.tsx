// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { renderWithI18n } from '../test/render';
import { must } from '../test/must';
import { SetSwitch } from '../components/molecules/SetItem';
import { Member } from '../components/organisms/GroupSheet/Member';
import { Slider } from '../components/atoms/Slider';
import { VolumeSlider } from '../components/molecules/VolumeSlider';

// High contrast (Windows, and forced colours in a browser) paints every box's background in
// the page's own colour and drops shadows. A switch, a slider and the bar on the speaker this
// page controls (SpeakersSheet.test) are drawn as coloured boxes, so there they vanished: a
// switch showed no state at all, a volume no level. Outlines are drawn in the text colour
// there, so each part that says something has one; transparent, it draws nothing elsewhere.
const edged = (el: Element | null | undefined, what: string) =>
  expect(getComputedStyle(must(el ?? undefined, what)).outlineStyle, what).toBe('solid');

describe('in forced colours', () => {
  it('a switch shows its track and where its knob is', () => {
    const view = renderWithI18n(
      <>
        <SetSwitch label="Auto-off" on onToggle={vi.fn()} />
        <Member picture={null} name="Phone" member first onToggle={vi.fn()} volume={20} />
      </>
    );
    for (const sw of view.getAllByRole('switch')) {
      const track = sw.querySelector('[aria-hidden="true"]');
      edged(track, 'track');
      edged(track?.firstElementChild, 'knob');
    }
  });

  it('a slider shows its rail, its level and its knob', () => {
    const view = renderWithI18n(
      <>
        <Slider value={30} onChange={vi.fn()} label="Bass" />
        <VolumeSlider value={30} onChange={vi.fn()} label="Volume" />
      </>
    );
    const [plain, volume] = view.getAllByRole('slider');
    const parts = [
      ...must(plain, 'plain slider').children,
      ...must(volume?.parentElement ?? undefined, 'volume track').children,
    ];
    expect(parts).toHaveLength(6);
    parts.forEach((part, i) => edged(part, `part ${i}`));
  });
});
