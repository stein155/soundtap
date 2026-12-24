// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState } from 'react';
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
  saving: Saving | null;
  setSaving: (saving: Saving | null) => void;
  holdForPreset: (entry: FavoriteEntry, store: (slot: number) => void) => void;
  // A show on its way to a preset: what a press of it starts is asked first.
  podcastPreset: PodcastPreset | null;
  setPodcastPreset: (preset: PodcastPreset | null) => void;
  openSearch: (mode: SearchMode) => void;
}

export function useLayers(): Layers {
  // Layers open independently, so one opened from another (the presets from now playing)
  // closes back onto it.
  const [open, setOpen] = useState(NONE);
  const show = (layer: Layer) => setOpen((o) => ({ ...o, [layer]: true }));
  const hide = (layer: Layer) => setOpen((o) => ({ ...o, [layer]: false }));
  // The speaker settings opens at: none from the menu, one from its card's gear.
  const [settingsFor, setSettingsFor] = useState<SettingsPlace>({
    speakerId: null,
    section: null,
    visit: 0,
  });
  const [search, setSearch] = useState<SearchMode | null>(null);
  // The whole recently played list, a main page like the sources.
  const [allRecent, setAllRecent] = useState(false);
  const [mediaServers, setMediaServers] = useState(false);
  const [podcasts, setPodcasts] = useState(false);
  const [addSpeaker, setAddSpeaker] = useState(false);
  // A main page takes the place of the one there is, and the layers above it close.
  const leave = () => {
    setOpen(NONE);
    setSearch(null);
    setAllRecent(false);
    setMediaServers(false);
    setPodcasts(false);
    setAddSpeaker(false);
  };
  const opener = (set: (open: true) => void) => () => {
    leave();
    set(true);
  };
  // Settings is a main page too: the bars stay below it.
  const showSettings = (speakerId: string | null, section: Section | null = null) => {
    setSettingsFor(({ visit }) => ({
      speakerId,
      section,
      visit: speakerId === null ? visit : visit + 1,
    }));
    leave();
    show('settings');
  };
  const [saving, setSaving] = useState<Saving | null>(null);
  const [podcastPreset, setPodcastPreset] = useState<PodcastPreset | null>(null);
  const holdForPreset = (entry: FavoriteEntry, store: (slot: number) => void) => {
    setSaving({ entry, store });
    show('presets');
  };
  const openSearch = (mode: SearchMode) => {
    leave();
    setSearch(mode);
  };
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
    saving,
    setSaving,
    holdForPreset,
    podcastPreset,
    setPodcastPreset,
    openSearch,
  };
}
