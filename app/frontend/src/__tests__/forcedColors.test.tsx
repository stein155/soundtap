// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { fireEvent, renderWithI18n } from '../test/render';
import { must } from '../test/must';
import { marks } from '../test/marks';
import { SetSwitch } from '../components/molecules/SetItem';
import { Member } from '../components/organisms/GroupSheet/Member';
import { Slider } from '../components/atoms/Slider';
import { VolumeSlider } from '../components/molecules/VolumeSlider';
import { SegmentedControl } from '../components/molecules/SegmentedControl';
import { NavList } from '../components/organisms/DrawerMenu/NavList';
import { VersionCard } from '../components/organisms/settings/UpdateSettings/VersionCard';
import { TextField } from '../components/atoms/TextField';
import { SelectField } from '../components/molecules/SelectField';
import { SearchBox } from '../components/organisms/SearchSheet/parts';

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

  // The chosen one of a few, marked only by a fill or a bar (StereoPairBusy.test: the side).
  it('the chosen segment, the page in the menu and a version on offer stand out', () => {
    const view = renderWithI18n(
      <>
        <SegmentedControl
          label="Clock"
          value={24}
          options={[
            { value: 12, label: '12h' },
            { value: 24, label: '24h' },
          ]}
          onChange={vi.fn()}
        />
        <VersionCard offer kicker="New" title="1.1" />
        <VersionCard kicker="Now" title="1.0" />
      </>
    );
    expect(marks(view.getByRole('radio', { name: '24h' })), '24h').toBe(true);
    expect(marks(view.getByRole('radio', { name: '12h' })), '12h').toBe(false);
    edged(view.getByRole('region', { name: '1.1' }), 'offer');
    expect(getComputedStyle(view.getByRole('region', { name: '1.0' })).outlineStyle).toBe('none');
    view.unmount();

    const go = vi.fn();
    const menu = renderWithI18n(
      <NavList
        at="spotify"
        onRecent={go}
        onSpotify={go}
        onTuneIn={go}
        onPodcasts={go}
        onMediaServers={go}
        onAddSpeaker={go}
        onSettings={go}
      />
    );
    const rows = menu.getAllByRole('button');
    const page = rows.filter((r) => r.getAttribute('aria-current') === 'page');
    expect(page).toHaveLength(1);
    for (const r of rows) expect(marks(r), r.textContent).toBe(page.includes(r));
  });

  // A field's focus ring is a shadow, which high contrast drops: without an outline as well,
  // nothing showed which field the keys would type in or change.
  it('a text field, a select and the search field show their focus', () => {
    const view = renderWithI18n(
      <>
        <TextField id="name" value="" onChangeText={vi.fn()} />
        <SelectField
          label="Wi-Fi"
          value="a"
          options={[{ value: 'a', label: 'Home' }]}
          onChange={vi.fn()}
        />
        <SearchBox
          inputRef={{ current: null }}
          value=""
          onChangeText={vi.fn()}
          onClear={vi.fn()}
          placeholder="Search"
          clearLabel="Clear"
        />
      </>
    );
    const text = must(view.container.querySelector('#name') ?? undefined, 'text field');
    const select = view.getByRole('combobox', { name: 'Wi-Fi' });
    const search = view.getByRole('searchbox', { name: 'Search' });
    const well = must(search.parentElement ?? undefined, 'search well');
    for (const [el, ring] of [
      [text, text],
      [select, select],
      [search, well],
    ] as const) {
      fireEvent.focus(el);
      edged(ring, `${el.tagName} focused`);
      fireEvent.blur(el);
      expect(getComputedStyle(ring).outlineStyle, `${el.tagName} at rest`).not.toBe('solid');
    }
  });
});
