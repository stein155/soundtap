// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { loadLanguage } from '../../../lib/i18n';
import * as api from '../../../lib/api/podcasts';
import type { Player, Podcasts as Household, Preset } from '../../../lib/types';
import { NotifyContext } from '../../../hooks/useNotify';
import { renderWithI18n, screen, waitFor, within } from '../../../test/render';
import { PodcastPreset } from './PodcastPreset';
import { Podcasts } from '.';

vi.mock('../../../lib/api/podcasts');

const MINUTE = 60_000;
const feed = 'https://pod.example/ochtend';
const show = { feed, name: 'De Ochtend', art: 'https://pod.example/o.jpg' };
const code = { feed: 'https://pod.example/broncode', name: 'Broncode', art: '' };
const [today, older] = [
  {
    id: 'e2',
    title: 'Kerst komt eraan',
    url: 'https://pod.example/2.mp3',
    published: Date.now(),
    durationMs: 22 * MINUTE,
  },
  { id: 'e1', title: 'Gisteren', url: 'https://pod.example/1.mp3', durationMs: 20 * MINUTE },
];
const household: Household = {
  shows: [{ ...show, updated: 1 }],
  progress: [
    {
      feed: code.feed,
      id: 'b1',
      title: 'Aflevering 12',
      show: 'Broncode',
      positionMs: 22 * MINUTE,
      durationMs: 40 * MINUTE,
      updated: 2,
    },
    { feed, id: 'e1', done: true, updated: 1 },
  ],
};
const idle: Player = { status: 'idle', station: null };
const on1 = (status: Player['status']): Player => ({
  status,
  station: {
    name: 'De Ochtend',
    art: '',
    tuneInId: null,
    track: today.title,
    artist: 'De Ochtend',
    podcast: { feed, episode: today.id },
  },
});

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(api.getPodcasts).mockResolvedValue(household);
  vi.mocked(api.getNewEpisodes).mockResolvedValue([
    { feed, show: 'De Ochtend', art: show.art, episode: today },
  ]);
  vi.mocked(api.getPodcast).mockResolvedValue({
    name: 'De Ochtend',
    art: show.art,
    episodes: [today, older],
  });
});

// The text of an element, its parts together: a line of a show's name and what is left.
const line =
  (text: string) =>
  (_: string, el: Element | null): boolean =>
    el?.textContent === text && [...el.children].every((c) => c.textContent !== text);

const open = (over: Partial<Parameters<typeof Podcasts>[0]> = {}, lang = 'en') => {
  const on = { back: vi.fn(), play: vi.fn(), playing: vi.fn() };
  renderWithI18n(
    <Podcasts
      speaker="kitchen"
      player={idle}
      onBack={on.back}
      onPlay={on.play}
      onPlaying={on.playing}
      {...over}
    />,
    { lang }
  );
  return on;
};

describe('Podcasts', () => {
  it('goes on with an episode, and lists what is new', async () => {
    const on = open();
    expect(await screen.findByText(line('Broncode · 18 min left'))).toBeInTheDocument();
    expect(await screen.findByText(line('De Ochtend · today · 22 min'))).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Play Aflevering 12' }));
    expect(on.play).toHaveBeenCalledWith(code, { id: 'b1', title: 'Aflevering 12' });
  });

  // One line cut short at its end: a long show name, or a long language's words, cut off
  // the time left. Only the name gives way now.
  it('keeps what is left of an episode whole after a long show name', async () => {
    open();
    const left = await screen.findByText('· 18 min left');
    expect(left.textContent).not.toContain('Broncode');
    expect(getComputedStyle(left).flexShrink).toBe('0');
    expect(getComputedStyle(screen.getByText('Broncode')).textOverflow).toBe('ellipsis');
  });

  it('opens a show, plays an episode of it, and goes back', async () => {
    const on = open();
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    await userEvent.click(within(rail).getByRole('button', { name: /De Ochtend/u }));
    expect(await screen.findByText('Usually about 22 minutes')).toBeInTheDocument();
    // Under the page's title, as its Episodes are: a third level skipped one.
    expect(screen.getByRole('heading', { name: 'De Ochtend', level: 2 })).toBeInTheDocument();
    expect(screen.getByText('Played')).toBeInTheDocument();
    await userEvent.click(screen.getByText('Kerst komt eraan'));
    expect(on.play).toHaveBeenCalledWith(show, today);
    await userEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(on.back).not.toHaveBeenCalled();
    expect(await screen.findByRole('list', { name: 'Your podcasts' })).toBeInTheDocument();
  });

  // One line cut a long title off after a few words; the list's other rows stay one line.
  it('lets an episode title on a show’s page run onto a second line', async () => {
    open();
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    await userEvent.click(within(rail).getByRole('button', { name: /De Ochtend/u }));
    const title = await screen.findByText('Kerst komt eraan');
    expect(getComputedStyle(title).whiteSpace).toBe('normal');
    expect(getComputedStyle(screen.getByText(/^today · /u)).whiteSpace).toBe('nowrap');
  });

  it('plays the show as a whole, and offers no preset: a held preset stores it', async () => {
    const on = open({ player: on1('playing') });
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    await userEvent.click(within(rail).getByRole('button', { name: /De Ochtend/u }));
    await userEvent.click(await screen.findByRole('button', { name: 'Play' }));
    expect(on.play).toHaveBeenCalledExactlyOnceWith(show);
    expect(screen.queryByRole('button', { name: 'Put on a preset' })).not.toBeInTheDocument();
    // The episode that is on opens now playing instead of starting again.
    await userEvent.click(await screen.findByRole('button', { name: 'Playing Kerst komt eraan' }));
    expect(on.playing).toHaveBeenCalledOnce();
    expect(on.play).toHaveBeenCalledOnce();
  });

  it.each([
    ['starting', `Connecting: ${today.title}`],
    ['playing', `Playing ${today.title}`],
  ] as const)('keeps the button of an episode that is %s, and opens it', async (status, name) => {
    const on = open({ player: on1(status) });
    await userEvent.click(await screen.findByRole('button', { name }));
    await userEvent.click(screen.getByText(today.title));
    expect(on.playing).toHaveBeenCalledTimes(2);
    expect(on.play).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: `Play ${today.title}` })).not.toBeInTheDocument();
  });

  it('finds a show and follows it', async () => {
    vi.mocked(api.searchPodcasts).mockResolvedValue([{ ...code, by: 'Studio' }]);
    open();
    await userEvent.click(await screen.findByRole('button', { name: 'Search for a podcast' }));
    await userEvent.type(screen.getByLabelText('Search for a podcast'), 'bron');
    await userEvent.click(await screen.findByRole('button', { name: /Broncode/u }));
    await userEvent.click(await screen.findByRole('button', { name: 'Follow' }));
    expect(api.followPodcast).toHaveBeenCalledWith(code, 'kitchen');
    // The household is read again, with the show in it.
    await waitFor(() => expect(api.getPodcasts).toHaveBeenCalledTimes(2));
  });

  it('says so when following fails', async () => {
    vi.mocked(api.unfollowPodcast).mockRejectedValue(new Error('no'));
    open();
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    await userEvent.click(within(rail).getByRole('button', { name: /De Ochtend/u }));
    await userEvent.click(await screen.findByRole('button', { name: 'Unfollow' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t save');
  });

  it('asks for an update on a speaker from before podcasts', async () => {
    vi.mocked(api.getPodcasts).mockRejectedValue(Object.assign(new Error('x'), { status: 404 }));
    open();
    expect(
      await screen.findByText('Update this speaker to listen to podcasts.')
    ).toBeInTheDocument();
  });

  it('is called podcasts in the page’s language', async () => {
    await loadLanguage('ru');
    vi.mocked(api.getPodcasts).mockRejectedValue(Object.assign(new Error('x'), { status: 404 }));
    open({}, 'ru');
    expect(await screen.findAllByRole('heading', { name: 'Подкасты' })).not.toHaveLength(0);
    expect(document.body.textContent).not.toMatch(/Podcasts/u);
    expect(document.querySelector('[aria-label="Podcasts"]')).toBeNull();
  });

  it('keeps the show open on another speaker, or asks for its update', async () => {
    const page = (speaker: string) => <Podcasts speaker={speaker} player={idle} onBack={vi.fn()} />;
    const { rerender } = renderWithI18n(page('kitchen'));
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    await userEvent.click(within(rail).getByRole('button', { name: /De Ochtend/u }));
    rerender(page('office'));
    expect(await screen.findByText('Usually about 22 minutes')).toBeInTheDocument();
    vi.mocked(api.getPodcasts).mockRejectedValue(Object.assign(new Error('x'), { status: 404 }));
    rerender(page('attic'));
    expect(
      await screen.findByText('Update this speaker to listen to podcasts.')
    ).toBeInTheDocument();
    expect(screen.queryByText('Usually about 22 minutes')).not.toBeInTheDocument();
  });

  // Another speaker followed a show: the revision moves and the page reads the podcasts again.
  it('shows a show followed on another speaker', async () => {
    const page = (revision: string) => (
      <Podcasts speaker="kitchen" player={idle} revision={revision} onBack={vi.fn()} />
    );
    const { rerender } = renderWithI18n(page('a'));
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    expect(within(rail).queryByRole('button', { name: /Broncode/u })).not.toBeInTheDocument();
    vi.mocked(api.getPodcasts).mockResolvedValue({
      ...household,
      shows: [...household.shows, { ...code, updated: 3 }],
    });
    rerender(page('a'));
    expect(api.getPodcasts).toHaveBeenCalledTimes(1);
    rerender(page('b'));
    expect(await within(rail).findByRole('button', { name: /Broncode/u })).toBeInTheDocument();
    expect(api.getPodcasts).toHaveBeenCalledTimes(2);
  });

  it('can unfollow a show whose feed is gone', async () => {
    vi.mocked(api.getPodcast).mockRejectedValue(Object.assign(new Error('x'), { status: 502 }));
    open();
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    await userEvent.click(within(rail).getByRole('button', { name: /De Ochtend/u }));
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Unfollow' }));
    expect(api.unfollowPodcast).toHaveBeenCalledWith(feed, 'kitchen');
  });

  it('says so when the newest episodes did not come, and reads them again', async () => {
    vi.mocked(api.getNewEpisodes).mockRejectedValueOnce(new Error('gone'));
    open();
    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }));
    expect(await screen.findByText(today.title)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument();
  });

  it('tries again when the speaker did not answer', async () => {
    vi.mocked(api.getPodcasts).mockRejectedValueOnce(new Error('gone'));
    open();
    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }));
    expect(await screen.findByRole('list', { name: 'Your podcasts' })).toBeInTheDocument();
  });

  it('only picks a show when choosing one', async () => {
    const pick = vi.fn();
    open({ onPick: pick, onPlay: undefined });
    const rail = await screen.findByRole('list', { name: 'Your podcasts' });
    expect(screen.queryByText('Continue listening')).not.toBeInTheDocument();
    await userEvent.click(within(rail).getByRole('button', { name: /De Ochtend/u }));
    expect(pick).toHaveBeenCalledWith(show);
    expect(api.getNewEpisodes).not.toHaveBeenCalled();
  });

  it('says what to search for when there is no show to choose', async () => {
    vi.mocked(api.getPodcasts).mockResolvedValue({ shows: [], progress: [] });
    open({ onPick: vi.fn(), onPlay: undefined });
    expect(
      await screen.findByText('Search for the podcast this alarm should play.')
    ).toBeInTheDocument();
  });
});

describe('PodcastPreset', () => {
  const jazz: Preset = { slot: 4, name: 'Jazz', tuneInId: 's1', location: 's1', logo: '' };
  const preset = { slot: 4, show };
  const props = { speaker: 'kitchen', presets: [null, null, null, jazz] };

  it('stores what a press starts, the newest not heard unless chosen otherwise', async () => {
    const [store, close] = [vi.fn().mockResolvedValue(undefined), vi.fn()];
    // Held from now playing: the feed has the cover.
    const bare = { slot: 4, show: { ...show, art: '' } };
    renderWithI18n(<PodcastPreset {...props} preset={bare} onStore={store} onClose={close} />);
    const date = new Intl.DateTimeFormat('en', { weekday: 'long', day: 'numeric', month: 'long' });
    expect(
      await screen.findByText(`Now: ${date.format(today.published)}, 22 min`)
    ).toBeInTheDocument();
    expect(screen.getByText('Now on preset 4: Jazz')).toBeInTheDocument();
    expect(api.getNewEpisodes).not.toHaveBeenCalled();
    expect(screen.getByRole('radio', { name: /The newest one/u })).toBeChecked();
    await userEvent.click(screen.getByRole('radio', { name: /Where I left off/u }));
    await userEvent.click(screen.getByRole('button', { name: 'Put on preset 4' }));
    expect(store).toHaveBeenCalledWith(4, {
      source: 'PODCAST',
      name: 'De Ochtend',
      location: `resume:${feed}`,
      art: show.art,
    });
    await waitFor(() => expect(close).toHaveBeenCalled());
  });

  it('stays open and says why it could not', async () => {
    const [store, close] = [vi.fn().mockRejectedValue(new Error('no')), vi.fn()];
    renderWithI18n(<PodcastPreset {...props} preset={preset} onStore={store} onClose={close} />);
    await userEvent.click(await screen.findByRole('button', { name: 'Put on preset 4' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t save');
    expect(close).not.toHaveBeenCalled();
  });

  it('leaves a failure to the notice once it is closed', async () => {
    let fail: (err: Error) => void = vi.fn();
    const store = vi.fn(
      async () =>
        new Promise<void>((_resolve, reject) => {
          fail = reject;
        })
    );
    const [notify, close] = [vi.fn(), vi.fn()];
    const page = (shown: typeof preset | null) => (
      <NotifyContext value={notify}>
        <PodcastPreset {...props} preset={shown} onStore={store} onClose={close} />
      </NotifyContext>
    );
    const { rerender } = renderWithI18n(page(preset));
    await userEvent.click(await screen.findByRole('button', { name: 'Put on preset 4' }));
    rerender(page(null));
    fail(new Error('no'));
    await waitFor(() =>
      expect(notify).toHaveBeenCalledWith(expect.stringContaining('Couldn’t save'))
    );
    expect(close).not.toHaveBeenCalled();
  });
});
