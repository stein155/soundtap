// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Button } from '../../atoms/Button';
import { Hint } from '../../atoms/Hint';
import { Icon } from '../../atoms/Icon';
import { StationLogo } from '../../atoms/StationLogo';
import { Hero, HeroActions, playStyle } from '../../molecules/Hero';
import { ListRow } from '../../molecules/ListRow';
import { SheetGroup } from '../../molecules/SheetGroup';
import { ListLoading } from '../../molecules/SheetLoading';
import { usePodcast, type Household } from '../../../hooks/usePodcasts';
import { useRun } from '../../../hooks/useRun';
import { initials } from '../../../lib/artwork';
import { useI18n } from '../../../lib/i18n';
import type { ShowRef } from '../../../lib/podcastRef';
import {
  dayText,
  follows,
  leftText,
  line,
  partOf,
  progressOf,
  usualMinutes,
} from '../../../lib/podcasts';
import type { RowState } from '../../../lib/station';
import type { Episode } from '../../../lib/types';
import type { Playing } from './Home';
import { Unread } from './parts';

// A show's cover beside its name and how long its episodes are, as a Spotify page's.
export function ShowHead({
  show: { name, art },
  episodes,
  children,
}: {
  readonly show: ShowRef;
  readonly episodes: readonly Episode[];
  readonly children?: ReactNode;
}): ReactElement {
  const { t } = useI18n();
  const usual = usualMinutes(episodes);
  return (
    <Hero
      cover={art || undefined}
      letters={initials(name)}
      title={name}
      sub={usual === null ? undefined : t('podUsual', { n: usual })}
    >
      {children}
    </Hero>
  );
}

// The head with what the show as a whole does: play it, and follow it.
function Head({
  show,
  episodes,
  household,
  onPlay,
}: {
  readonly show: ShowRef;
  readonly episodes: readonly Episode[];
  readonly household: Household;
  // Left out while there is nothing to play: the feed is still read, or is gone.
  readonly onPlay: (() => void) | undefined;
}): ReactElement {
  const { t } = useI18n();
  const { busy, error, run } = useRun();
  const followed = follows(household.value?.shows ?? [], show.feed);
  return (
    <>
      <ShowHead show={show} episodes={episodes}>
        <HeroActions>
          <Button
            variant="primary"
            small
            style={playStyle}
            disabled={onPlay === undefined}
            onPress={onPlay}
          >
            <Icon.play width="12" height="12" aria-hidden="true" />
            {t('play')}
          </Button>
          <Button
            small
            variant="ghost"
            style={playStyle}
            disabled={busy || household.value === undefined}
            busy={busy}
            onPress={() => {
              run(async () => household.follow(show, !followed));
            }}
          >
            {t(followed ? 'podUnfollow' : 'podFollow')}
          </Button>
        </HeroActions>
      </ShowHead>
      {error !== '' && (
        <Hint error followed role="alert">
          {error}
        </Hint>
      )}
    </>
  );
}

// What the row of the episode that plays or is about to says to a screen reader.
function saying(state: RowState, title: string, t: ReturnType<typeof useI18n>['t']) {
  if (state === 'playing') return t('playingWhat', { name: title });
  return state === 'starting' ? t('connectingWhat', { name: title }) : undefined;
}

// A show: play it as its preset would, follow it, or play one of its newest episodes.
export function PodcastShowPage({
  show,
  speaker,
  household,
  playing,
}: {
  readonly show: ShowRef;
  readonly speaker: string;
  readonly household: Household;
  readonly playing: Playing;
}): ReactElement {
  const { t, lang } = useI18n();
  const { state, value, retry } = usePodcast(speaker, show.feed);
  const heard = household.value?.progress ?? [];
  // It stays open when another speaker is chosen, and that one may be from before podcasts.
  if (household.state === 'old') return <Unread state="old" onRetry={household.retry} />;
  const episodes = value?.episodes ?? [];
  // Covers only where episodes have their own: the show's is in the head already. One
  // without then gets the show's, so the titles stay in line.
  const covers = episodes.some((episode) => Boolean(episode.art));
  return (
    <>
      {/* Also without its episodes: a show whose feed is gone can still be unfollowed. */}
      <Head
        key={speaker}
        show={show}
        episodes={episodes}
        household={household}
        onPlay={value && (() => playing.play(show))}
      />
      {state === 'loading' && <ListLoading />}
      {/* The speaker has podcasts, so a 404 here is a feed with no podcast in it. */}
      {state !== 'loading' && !value && <Unread state="failed" onRetry={retry} />}
      {value && (
        <SheetGroup title={t('podEpisodes')}>
          {episodes.map((episode) => {
            const progress = progressOf(heard, show.feed, episode.id);
            const on = playing.stateOf(show.feed, episode.id);
            return (
              <ListRow
                key={episode.id}
                art={
                  covers && (
                    <StationLogo
                      src={(episode.art ?? show.art) || null}
                      initials={initials(episode.title)}
                    />
                  )
                }
                small
                bare
                twoLines
                title={episode.title}
                subtitle={line(
                  dayText(episode.published, lang),
                  leftText(progress, episode.durationMs, t)
                )}
                faded={progress?.done === true}
                progress={partOf(progress)}
                state={on}
                label={saying(on, episode.title, t)}
                // The one that is on opens now playing: playing it again would do nothing.
                onPress={on === 'idle' ? () => playing.play(show, episode) : playing.open}
              />
            );
          })}
        </SheetGroup>
      )}
    </>
  );
}
