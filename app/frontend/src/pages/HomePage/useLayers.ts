// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useRef, useState } from 'react';
import type { ScenePlace } from '../../components/organisms/Scenes/place';
import type { SearchMode } from '../../components/organisms/SearchSheet';
import type { ShowRef } from '../../lib/podcastRef';
import type { FavoriteEntry } from '../../lib/types';
import type { Section } from '../../components/organisms/settings/SpeakerSettings/groups';

type Layer = 'drawer' | 'presets' | 'settings' | 'speakers' | 'group' | 'nowPlaying' | 'volume';
const NONE: Record<Layer, boolean> = {
  drawer: false,
  presets: false,
  settings: false,
  speakers: false,
  group: false,
  nowPlaying: false,
  volume: false,
};

// What a long press in a browse list holds, on its way to a preset.
interface Saving {
  entry: FavoriteEntry;
  store: (slot: number) => void;
}

// The slot a podcast goes on, and the show.
interface PodcastPreset {
  slot: number;
  show: ShowRef;
}

// Where settings opens: at a speaker, at a page of that speaker's, or at the overview.
// visit counts the openings at a speaker, each a fresh start.
interface SettingsPlace {
  speakerId: string | null;
  section: Section | null;
  visit: number;
}

// Runs go at once, or after the owner's answer.
type Ask = (go: () => void) => void;

// What is open on the home page: the layers over it, and the source page under them.
export interface Layers {
  open: Record<Layer, boolean>;
  show: (layer: Layer) => void;
  hide: (layer: Layer) => void;
  settingsFor: SettingsPlace;
  showSettings: (speakerId: string | null, section?: Section) => void;
  search: SearchMode | null;
  setSearch: (mode: SearchMode | null) => void;
  allRecent: boolean;
  setAllRecent: (all: boolean) => void;
  // The media servers, a source of their own from the menu: a main page like the others.
  mediaServers: boolean;
  setMediaServers: (open: boolean) => void;
  openMediaServers: () => void;
  // The podcasts, a main page like the media servers.
  podcasts: boolean;
  setPodcasts: (open: boolean) => void;
  openPodcasts: () => void;
  // Adding a speaker: putting SoundTap on another SoundTouch, from the menu. A main page too.
  addSpeaker: boolean;
  setAddSpeaker: (open: boolean) => void;
  openAddSpeaker: () => void;
  // A scene to make, to change or to put on a preset: a main page too.
  scene: ScenePlace | null;
  setScene: (place: ScenePlace | null) => void;
  // A page with something to lose asks before another takes its place: it hands its question
  // here (null once it is gone), and goes on once that is answered.
  askFirst: (ask: Ask | null) => void;
  goHome: () => void;
  saving: Saving | null;
  setSaving: (saving: Saving | null) => void;
  holdForPreset: (entry: FavoriteEntry, store: (slot: number) => void) => void;
  // A show on its way to a preset: what a press of it starts is asked first.
  podcastPreset: PodcastPreset | null;
  setPodcastPreset: (preset: PodcastPreset | null) => void;
  openSearch: (mode: SearchMode) => void;
}

// The question of a page with something to lose, and a way off the page that asks it.
function useQuestion(): { askFirst: (ask: Ask | null) => void; leave: Ask } {
  const question = useRef<Ask | null>(null);
  const askFirst = useCallback((ask: Ask | null) => {
    question.current = ask;
  }, []);
  const leave = (go: () => void) => {
    if (question.current) question.current(go);
    else go();
  };
  return { askFirst, leave };
}

const NO_PLACE: SettingsPlace = { speakerId: null, section: null, visit: 0 };

export function useLayers(): Layers {
  // Layers open independently, so one opened from another (the presets from now playing)
  // closes back onto it.
  const [open, setOpen] = useState(NONE);
  const show = (layer: Layer) => setOpen((o) => ({ ...o, [layer]: true }));
  const hide = (layer: Layer) => setOpen((o) => ({ ...o, [layer]: false }));
  // The speaker settings opens at: none from the menu, one from its card's gear.
  const [settingsFor, setSettingsFor] = useState(NO_PLACE);
  const [search, setSearch] = useState<SearchMode | null>(null);
  // The whole recently played list, a main page like the sources.
  const [allRecent, setAllRecent] = useState(false);
  const [mediaServers, setMediaServers] = useState(false);
  const [podcasts, setPodcasts] = useState(false);
  const [addSpeaker, setAddSpeaker] = useState(false);
  const [scene, setScene] = useState<ScenePlace | null>(null);
  const { askFirst, leave } = useQuestion();
  // A main page is about to open: the others close, and the layers over them.
  const clear = (over: typeof NONE = NONE) => {
    setOpen(over);
    setSearch(null);
    setAllRecent(false);
    setMediaServers(false);
    setPodcasts(false);
    setAddSpeaker(false);
    setScene(null);
  };
  // Settings is a main page too: the other layers close, the bars stay below it.
  const goSettings = (speakerId: string | null, section: Section | null) => {
    setSettingsFor(({ visit }) => ({
      speakerId,
      section,
      visit: speakerId === null ? visit : visit + 1,
    }));
    clear({ ...NONE, settings: true });
  };
  const showSettings = (speakerId: string | null, section: Section | null = null) =>
    leave(() => goSettings(speakerId, section));
  const [saving, setSaving] = useState<Saving | null>(null);
  const [podcastPreset, setPodcastPreset] = useState<PodcastPreset | null>(null);
  const holdForPreset = (entry: FavoriteEntry, store: (slot: number) => void) => {
    setSaving({ entry, store });
    show('presets');
  };
  const openSearch = (mode: SearchMode) =>
    leave(() => {
      clear();
      setSearch(mode);
    });
  // Opens a main page that takes no more than that.
  const opener = (set: (open: true) => void) => () =>
    leave(() => {
      clear();
      set(true);
    });
  return {
    open,
    show,
    hide,
    settingsFor,
    showSettings,
    search,
    setSearch,
    allRecent,
    setAllRecent,
    mediaServers,
    setMediaServers,
    openMediaServers: opener(setMediaServers),
    podcasts,
    setPodcasts,
    openPodcasts: opener(setPodcasts),
    addSpeaker,
    setAddSpeaker,
    openAddSpeaker: opener(setAddSpeaker),
    scene,
    setScene,
    askFirst,
    goHome: () => leave(clear),
    saving,
    setSaving,
    holdForPreset,
    podcastPreset,
    setPodcastPreset,
    openSearch,
  };
}
