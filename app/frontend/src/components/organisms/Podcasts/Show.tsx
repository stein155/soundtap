// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { Hint } from '../../atoms/Hint';
import { Art, artLook } from '../../molecules/Art';
import { SheetGroup } from '../../molecules/SheetGroup';
import { ListLoading } from '../../molecules/SheetLoading';
import { usePodcast, type Household } from '../../../hooks/usePodcasts';
import { failureText } from '../../../lib/failure';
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
import type { Episode } from '../../../lib/types';
import type { Playing } from './Home';
import { pc } from './look';
import { EpisodeRow, Unread } from './parts';

// A show's cover beside its name and how long its episodes are.
export function ShowHead({
  show: { name, art },
  episodes,
}: {
  readonly show: ShowRef;
  readonly episodes: readonly Episode[];
}): ReactElement {
  const { t } = useI18n();
  const usual = usualMinutes(episodes);
  return (
    <View style={[pc.white, pc.inset, pc.head]}>
      <Art src={art} name={name} look={artLook.show} />
      <View style={pc.headText}>
        <Text role="heading" aria-level={2} style={pc.name}>
          {name}
        </Text>
        {usual !== null && <Text style={pc.about}>{t('podUsual', { n: usual })}</Text>}
      </View>
    </View>
  );
}

function Buttons({
  show,
  household,
  onHold,
}: {
  readonly show: ShowRef;
  readonly household: Household;
  readonly onHold: (() => void) | undefined;
}): ReactElement {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const followed = follows(household.value?.shows ?? [], show.feed);
  const toggle = async () => {
    setBusy(true);
    setError('');
    try {
      await household.follow(show, !followed);
    } catch (err) {
      setError(failureText(err, t('saveFailed'), t));
    } finally {
      setBusy(false);
    }
  };
  return (
    <View style={[pc.white, pc.inset]}>
      <View style={pc.buttons}>
        <Button
          small
          variant={followed ? 'ghost' : 'primary'}
          disabled={busy || household.value === undefined}
          busy={busy}
          onPress={() => {
            void toggle();
          }}
        >
          {t(followed ? 'podUnfollow' : 'podFollow')}
        </Button>
        {onHold && (
          <Button small variant="ghost" onPress={onHold}>
            {t('presetPut')}
          </Button>
        )}
      </View>
      {error !== '' && (
        <Hint error followed role="alert">
          {error}
        </Hint>
      )}
    </View>
  );
}

// A show: follow it, put it on a preset, or play one of its newest episodes.
export function PodcastShowPage({
  show,
  speaker,
  household,
  playing,
  onHold,
}: {
  readonly show: ShowRef;
  readonly speaker: string;
  readonly household: Household;
  readonly playing: Playing;
  readonly onHold: (() => void) | undefined;
}): ReactElement {
  const { t, lang } = useI18n();
  const { state, value, retry } = usePodcast(speaker, show.feed);
  const heard = household.value?.progress ?? [];
  // It stays open when another speaker is chosen, and that one may be from before podcasts.
  if (household.state === 'old') return <Unread state="old" onRetry={household.retry} />;
  return (
    <>
      <ShowHead show={show} episodes={value?.episodes ?? []} />
      {/* Also without its episodes: a show whose feed is gone can still be unfollowed. */}
      <Buttons key={speaker} show={show} household={household} onHold={onHold} />
      {state === 'loading' && <ListLoading />}
      {/* The speaker has podcasts, so a 404 here is a feed with no podcast in it. */}
      {state !== 'loading' && !value && <Unread state="failed" onRetry={retry} />}
      {value && (
        <SheetGroup title={t('podEpisodes')}>
          {value.episodes.map((episode) => {
            const progress = progressOf(heard, show.feed, episode.id);
            return (
              <EpisodeRow
                key={episode.id}
                title={episode.title}
                sub={line(
                  dayText(episode.published, lang),
                  leftText(progress, episode.durationMs, t)
                )}
                part={partOf(progress)}
                heard={progress?.done === true}
                state={playing.stateOf(show.feed, episode.id)}
                onPlay={() => playing.play(show, episode)}
                onPlaying={playing.open}
              />
            );
          })}
        </SheetGroup>
      )}
    </>
  );
}
