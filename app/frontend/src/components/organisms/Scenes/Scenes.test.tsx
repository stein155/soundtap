// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState } from 'react';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { resetSpeakerResources } from '../../../hooks/speaker/store';
import { preset, room, scene, selectedRoom } from '../../../hooks/testFixtures';
import * as api from '../../../lib/api';
import { loadLanguage, makeT } from '../../../lib/i18n';
import type { Preset, Scene } from '../../../lib/types';
import { renderWithI18n } from '../../../test/render';
import type { ScenePlace } from './place';
import { ScenePages } from './ScenePages';
import { Scenes } from '.';

vi.mock('../../../lib/api');

const kitchen = room({ id: 'kitchen', name: 'Kitchen', volume: 24 });
const office = room({ id: 'office', name: 'Office', volume: 10 });
const dinner = scene();

beforeEach(() => {
  vi.resetAllMocks();
  resetSpeakerResources();
});

const jazz = { name: 'Jazz', art: '', tuneInId: 's1', track: '', artist: '' };
const on = (lead = kitchen, presets: (Preset | null)[] = [preset(), null], loading = false) =>
  selectedRoom({
    speaker: lead === kitchen ? '' : lead.id,
    rooms: [kitchen, office],
    lead,
    live: { player: { status: 'playing', station: jazz }, presets, loading },
  });
type Selected = ReturnType<typeof on>;

const playback = { playScene: vi.fn(), storeScene: vi.fn(), startingScene: '' };
const notify = vi.fn();
let leaveFor: ((go: () => void) => void) | null = null;

// Home as HomePage has it: the scenes, or the page that is open about one.
function Home({
  selected,
  starting = '',
}: {
  readonly selected: Selected;
  readonly starting?: string;
}) {
  const [place, setPlace] = useState<ScenePlace | null>(null);
  if (!place)
    return (
      <Scenes
        selected={selected}
        playback={{ ...playback, startingScene: starting }}
        notify={notify}
        onOpen={setPlace}
      />
    );
  return (
    <ScenePages
      place={place}
      onPlace={setPlace}
      onMenu={vi.fn()}
      askFirst={(ask) => {
        leaveFor = ask;
      }}
      selected={selected}
      playback={playback}
    />
  );
}

// Home with these scenes, on Kitchen, which plays a station.
const home = (list: Scene[] | null, selected = on()) => {
  vi.mocked(api.getScenes).mockResolvedValue({ list });
  return renderWithI18n(<Home selected={selected} />);
};
const press = async (name: RegExp | string) =>
  userEvent.click(await screen.findByRole('button', { name }));
const slot = async (name: RegExp | string) => screen.findByRole('checkbox', { name });

// The ⋯ on a card, which a mouse does not see: the keyboard's way to the long press.
const more = async () => {
  const button = await screen.findByRole('button', { name: 'More for Dinner' });
  act(() => button.focus());
  await userEvent.keyboard('{Enter}');
};

describe('Scenes', () => {
  it('starts a scene with a tap, and shows the one that is starting', async () => {
    const { rerender } = home([dinner]);
    await press('Dinner Jazz · Kitchen · 24');
    expect(playback.playScene).toHaveBeenCalledWith(dinner);
    rerender(<Home selected={on()} starting="dinner" />);
    expect(screen.getByRole('button', { name: /^Dinner/u })).toHaveAttribute('aria-busy', 'true');
  });

  it('says what scenes are for while there are none', async () => {
    home([]);
    expect(await screen.findByText(/^One tap starts your music/u)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New' })).toBeInTheDocument();
  });

  // Nothing below them may move while the speaker has not answered.
  it('keeps the place of the scenes until the speaker has said it knows none', async () => {
    let answer: (scenes: { list: null }) => void = vi.fn();
    vi.mocked(api.getScenes).mockReturnValue(
      new Promise((resolve) => {
        answer = resolve;
      })
    );
    renderWithI18n(<Home selected={on()} />);
    expect(screen.getByRole('heading', { name: 'Scenes' })).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Loading…');
    await act(async () => {
      answer({ list: null });
      await Promise.resolve();
    });
    expect(screen.queryByText('Scenes')).not.toBeInTheDocument();
  });

  it('keeps that place when the speaker does not answer', async () => {
    vi.mocked(api.getScenes).mockResolvedValue(null);
    renderWithI18n(<Home selected={on()} />);
    await waitFor(() => expect(api.getScenes).toHaveBeenCalled());
    expect(screen.getByRole('status')).toBeInTheDocument();
  });

  it('asks before it deletes a scene, and says which one a speaker kept', async () => {
    home([dinner]);
    await more();
    await press('Delete scene');
    const question = await screen.findByRole('dialog', { name: 'Delete scene' });
    // The actions are gone before the question comes.
    expect(screen.queryByRole('dialog', { name: 'Dinner' })).not.toBeInTheDocument();
    expect(api.deleteScene).not.toHaveBeenCalled();
    vi.mocked(api.deleteScene).mockRejectedValue(new Error('no'));
    await userEvent.click(within(question).getByRole('button', { name: /^Remove|^Delete/u }));
    expect(api.deleteScene).toHaveBeenCalledWith('dinner', '');
    await waitFor(() => expect(notify).toHaveBeenCalledWith('Dinner couldn’t be deleted'));
    // The focus is back on the card's button.
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'More for Dinner' })).toHaveFocus()
    );
  });
});

describe('a scene’s page', () => {
  // What plays now, where it plays and as loud: only a name is left to give.
  it('makes a scene of what plays now, and offers a preset for it', async () => {
    home([]);
    await press('New');
    const save = await screen.findByRole('button', { name: 'Save scene' });
    expect(save).toBeDisabled();
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), ' Lunch ');
    await userEvent.click(screen.getByRole('checkbox', { name: /^Office/u }));
    const lunch = scene({ id: 'lunch', name: 'Lunch' });
    vi.mocked(api.addScene).mockResolvedValue(lunch);
    await userEvent.click(save);
    expect(api.addScene).toHaveBeenCalledWith(
      {
        name: 'Lunch',
        item: { source: 'TUNEIN', name: 'Jazz', location: 's1', art: '' },
        rooms: [
          { id: 'kitchen', name: 'Kitchen', volume: 24 },
          { id: 'office', name: 'Office', volume: 10 },
        ],
      },
      ''
    );
    // The page that comes takes the focus, with its name.
    expect(await screen.findByRole('region', { name: 'Scene saved' })).toHaveFocus();
  });

  it('takes no scene without a speaker, and says above the button why it is refused', async () => {
    home([dinner]);
    await more();
    await press('Change');
    const save = await screen.findByRole('button', { name: 'Save scene' });
    const part = screen.getByRole('checkbox', { name: 'Kitchen' });
    await userEvent.click(part);
    expect(save).toBeDisabled();
    await userEvent.click(part);
    vi.mocked(api.putScene).mockRejectedValue(new Error('no'));
    await userEvent.click(save);
    expect(api.putScene).toHaveBeenCalledWith(dinner, '');
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t save');
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('Dinner');
  });

  // Its speaker is off for good or only for now: that is not for the page to say.
  it('keeps a speaker the scene has that is not around, and says it does not answer', async () => {
    home([scene({ rooms: [{ id: 'attic', name: 'Attic', volume: 7 }] })]);
    await more();
    await press('Change');
    expect(await screen.findByRole('checkbox', { name: 'Attic Not responding' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: /^Kitchen/u })).not.toBeChecked();
  });

  it('goes on when another speaker is picked, and keeps the scene where it began', async () => {
    const { rerender } = home([dinner]);
    await more();
    await press('Change');
    await userEvent.type(await screen.findByRole('textbox', { name: 'Name' }), ' late');
    rerender(<Home selected={on(office)} />);
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('Dinner late');
    vi.mocked(api.putScene).mockResolvedValue(dinner);
    await press('Save scene');
    expect(api.putScene).toHaveBeenCalledWith({ ...dinner, name: 'Dinner late' }, '');
  });

  it('asks before changes are dropped, by its own Back and by the menu', async () => {
    home([dinner]);
    await more();
    await press('Change');
    const name = await screen.findByRole('textbox', { name: 'Name' });
    const go = vi.fn();
    const menu = () =>
      act(() => {
        leaveFor?.(go);
      });
    menu();
    expect(go).toHaveBeenCalledTimes(1);
    await userEvent.type(name, '!');
    await userEvent.tab();
    menu();
    expect(go).toHaveBeenCalledTimes(1);
    await press('Cancel');
    await press('Back');
    await press('Discard');
    expect(await screen.findByRole('heading', { name: 'Scenes' })).toBeInTheDocument();
    expect(leaveFor).toBeNull();
  });

  it('marks what the scene plays among the presets, and takes another', async () => {
    const radio = preset({ slot: 2, name: 'Radio', tuneInId: 's2' });
    home([dinner], on(kitchen, [preset({ name: 'Jazz', tuneInId: 's1' }), radio]));
    await more();
    await press('Change');
    await press(/^Jazz/u);
    expect(await screen.findByRole('radio', { name: /^Jazz/u })).toBeChecked();
    await userEvent.click(screen.getByRole('radio', { name: /^Radio/u }));
    await press('Done');
    expect(await screen.findByRole('button', { name: /^Radio/u })).toBeInTheDocument();
  });
});

describe('a scene with a podcast', () => {
  const feed = 'https://pod.example/feed';
  const item = { source: 'PODCAST', name: 'De Ochtend', location: `new:${feed}`, art: '' };

  it('takes the show that plays, not its one episode', async () => {
    const station = { ...jazz, name: 'De Ochtend', podcast: { feed, episode: 'e1' } };
    vi.mocked(api.addScene).mockResolvedValue(scene());
    const selected = on();
    home([], { ...selected, live: { ...selected.live, player: { status: 'playing', station } } });
    await press('New');
    await userEvent.type(await screen.findByRole('textbox', { name: 'Name' }), 'Morning');
    await press('Save scene');
    expect(api.addScene).toHaveBeenCalledWith(expect.objectContaining({ item }), '');
  });

  it('takes one from a preset as the preset plays it', async () => {
    const stored = preset({ slot: 2, name: item.name, source: 'PODCAST', tuneInId: null });
    home([dinner], on(kitchen, [preset(), { ...stored, location: `latest:${feed}` }]));
    await more();
    await press('Change');
    await press(/^Jazz/u);
    await userEvent.click(await screen.findByRole('radio', { name: /^De Ochtend/u }));
    await press('Done');
    await press('Save scene');
    expect(api.putScene).toHaveBeenCalledWith(
      expect.objectContaining({ item: { ...item, location: `latest:${feed}` } }),
      ''
    );
  });
});

describe('a scene on a preset', () => {
  const open = async (selected = on()) => {
    const shown = home([dinner], selected);
    await more();
    await press('Put on a preset');
    await screen.findByText('Dinner');
    return shown;
  };

  it('puts the scene on the preset that was chosen, only with the button', async () => {
    await open();
    const first = await slot('Preset 1, now Jazz');
    await userEvent.click(first);
    expect(first).toBeChecked();
    expect(first).toHaveTextContent('Dinner');
    expect(
      screen.getByText('Jazz then goes from preset 1. Tap again to leave it.')
    ).toBeInTheDocument();
    expect(playback.storeScene).not.toHaveBeenCalled();
    await userEvent.click(await slot('Preset 2, Empty'));
    expect(first).not.toBeChecked();
    await press('Put on preset 2');
    expect(playback.storeScene).toHaveBeenCalledWith(2, dinner);
    expect(await screen.findByRole('heading', { name: 'Scenes' })).toBeInTheDocument();
  });

  it('lets go of the preset at a second tap', async () => {
    await open();
    const first = await slot('Preset 1, now Jazz');
    await userEvent.click(first);
    await userEvent.click(first);
    expect(first).not.toBeChecked();
    await press('Done');
    expect(playback.storeScene).not.toHaveBeenCalled();
  });

  it('says on the page itself that the speaker refused', async () => {
    playback.storeScene.mockRejectedValue(new Error('no'));
    await open();
    await userEvent.click(await slot('Preset 2, Empty'));
    await press('Put on preset 2');
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t save');
    expect(await slot('Preset 2, Empty')).toBeChecked();
  });

  it('numbers a preset as the page’s language does', async () => {
    await loadLanguage('hu');
    const t = makeT('hu');
    vi.mocked(api.getScenes).mockResolvedValue({ list: [dinner] });
    renderWithI18n(<Home selected={on()} />, { lang: 'hu' });
    const button = await screen.findByRole('button', { name: t('moreFor', { name: 'Dinner' }) });
    act(() => button.focus());
    await userEvent.keyboard('{Enter}');
    await press(t('presetPut'));
    expect(await slot('2. programhely, Szabad')).toBeInTheDocument();
  });

  it('calls no preset empty while they load', async () => {
    await open(on(kitchen, [null, null], true));
    expect(await slot('Preset 1, Loading…')).toHaveAttribute('aria-disabled', 'true');
    expect(screen.queryByText('Empty')).not.toBeInTheDocument();
  });
});
