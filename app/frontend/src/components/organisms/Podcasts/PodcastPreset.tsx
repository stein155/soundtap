// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { Hint } from '../../atoms/Hint';
import { Frame } from '../../molecules/SaveBar';
import { SetMenu } from '../../molecules/SetMenu';
import { Sheet } from '../../molecules/Sheet';
import { SheetModal } from '../../molecules/SheetModal';
import { useNotify } from '../../../hooks/useNotify';
import { usePodcast, usePodcasts } from '../../../hooks/usePodcasts';
import { useRadioKeys } from '../../../hooks/useRadioKeys';
import { failureText } from '../../../lib/failure';
import { useI18n, type I18nKey } from '../../../lib/i18n';
import type { ShowRef } from '../../../lib/podcastRef';
import { dateText, lengthText, newestUnheard, podcastEntry } from '../../../lib/podcasts';
import type { FavoriteEntry, PodcastPick, Preset } from '../../../lib/types';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import { asDiv } from '../../../ui/tokens';
import { pc } from './look';
import { ShowHead } from './Show';

const CHOICES: { pick: PodcastPick; name: I18nKey; sub?: I18nKey }[] = [
  { pick: 'new', name: 'podPickNew' },
  { pick: 'resume', name: 'podPickResume', sub: 'podPickResumeSub' },
  { pick: 'latest', name: 'podPickLatest', sub: 'podPickLatestSub' },
];

// What the first choice would start now: when it came out, and how long it is.
function useNow(speaker: string, feed: string) {
  const { t, lang } = useI18n();
  const { value } = usePodcast(speaker, feed);
  const heard = usePodcasts(speaker, '', false).value?.progress ?? [];
  const episodes = value?.episodes ?? [];
  const next = newestUnheard(heard, feed, episodes);
  const episode = next && [
    dateText(next.published, lang) || next.title,
    lengthText(next.durationMs, t),
  ];
  return {
    episodes,
    art: value?.art ?? '',
    now: episode ? t('podNow', { episode: episode.filter(Boolean).join(', ') }) : '',
  };
}

function Choices({
  pick,
  now,
  onChange,
}: {
  readonly pick: PodcastPick;
  readonly now: string;
  readonly onChange: (pick: PodcastPick) => void;
}): ReactElement {
  const { t } = useI18n();
  const keys = useRadioKeys(
    CHOICES.length,
    CHOICES.findIndex((choice) => choice.pick === pick),
    (i) => {
      const next = CHOICES[i];
      if (next) onChange(next.pick);
    }
  );
  return (
    <View role="radiogroup" aria-label={t('podPresetWhat')} style={asDiv}>
      <SetMenu title={t('podPresetWhat')}>
        {CHOICES.map((choice, i) => {
          const on = choice.pick === pick;
          const sub = choice.sub ? t(choice.sub) : now;
          return (
            <Tap
              key={choice.pick}
              role="radio"
              checked={on}
              tabIndex={keys.tabIndex(i)}
              onKeyDown={keys.onKeyDown}
              onPress={() => onChange(choice.pick)}
              style={pc.choice}
              hoveredStyle={pc.hovered}
              pressedStyle={pc.pressed}
            >
              <View aria-hidden style={[pc.dot, on && pc.dotOn]} />
              <View style={pc.text}>
                <Text style={pc.choiceName}>{t(choice.name)}</Text>
                {sub !== '' && <Text style={pc.choiceSub}>{sub}</Text>}
              </View>
            </Tap>
          );
        })}
      </SetMenu>
    </View>
  );
}

interface PageProps {
  readonly speaker: string;
  readonly presets: readonly (Preset | null)[];
  // Stores it and says so, with a way back; rejects when the speaker refuses.
  readonly onStore: (slot: number, entry: FavoriteEntry) => Promise<void>;
}

// Saving, and what went wrong with it. Closed meanwhile, the page has no place left to say
// that, and the app's notice does. Not useRun: that one writes to a page that may be gone,
// and lets go of busy before this page has closed.
function useSaving(open: boolean, close: () => void) {
  const { t } = useI18n();
  const notify = useNotify();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const here = useRef(open);
  useEffect(() => {
    here.current = open;
    return () => {
      here.current = false;
    };
  }, [open]);
  const save = async (store: () => Promise<void>) => {
    setBusy(true);
    setError('');
    try {
      await store();
      if (here.current) close();
    } catch (err) {
      const why = failureText(err, t('saveFailed'), t);
      if (!here.current) {
        notify?.(why);
        return;
      }
      setError(why);
      setBusy(false);
    }
  };
  return { busy, error, save };
}

function Page({
  slot,
  show: held,
  open,
  speaker,
  presets,
  onStore,
  close,
}: PageProps & {
  readonly slot: number;
  readonly show: ShowRef;
  readonly open: boolean;
  readonly close: () => void;
}): ReactElement {
  const { t } = useI18n();
  const [pick, setPick] = useState<PodcastPick>('new');
  const { busy, error, save } = useSaving(open, close);
  const { episodes, art, now } = useNow(speaker, held.feed);
  // Held from now playing it came without its show's cover, which the feed has.
  const show = { ...held, art: held.art || art };
  // The slot as it was found: once stored, the page would name the show itself.
  const [before] = useState(presets[slot - 1]);
  const title = t('presetNumber', { slot });
  return (
    <Sheet onBack={close} headline={title} label={title}>
      <ShowHead show={show} episodes={episodes} />
      <Choices pick={pick} now={now} onChange={setPick} />
      {before && (
        <Text {...paragraph} style={pc.onPreset}>
          {t('podPresetNow', { slot, name: before.name })}
        </Text>
      )}
      {error !== '' && (
        <Hint error role="alert">
          {error}
        </Hint>
      )}
      <Frame>
        <Button
          wide
          variant="stockholm"
          disabled={busy}
          busy={busy}
          onPress={() => {
            void save(async () => onStore(slot, podcastEntry(show, pick)));
          }}
        >
          {t('podPresetSet', { slot })}
        </Button>
      </Frame>
    </Sheet>
  );
}

// A show on its way to a preset: what a press of that preset starts.
export function PodcastPreset({
  preset,
  onClose,
  ...page
}: PageProps & {
  // The slot and the show; null closes it.
  readonly preset: { slot: number; show: ShowRef } | null;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  // The show stays drawn while the page fades away.
  const [shown, setShown] = useState(preset);
  if (preset && preset !== shown) setShown(preset);
  return (
    <SheetModal open={preset !== null} onClose={onClose} label={t('presetPut')} variant="page">
      {(close) => shown && <Page {...shown} {...page} open={preset !== null} close={close} />}
    </SheetModal>
  );
}
