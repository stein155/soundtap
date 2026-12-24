// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { DrawerPage, NavTargets } from '../../components/organisms/DrawerMenu';
import type { Layers } from './useLayers';

// The main page on screen, in the order SourcePage picks it: the menu marks its row.
function navAt({
  open,
  mediaServers,
  podcasts,
  addSpeaker,
  search,
}: Layers): DrawerPage | undefined {
  if (open.settings) return 'settings';
  if (mediaServers) return 'mediaservers';
  if (podcasts) return 'podcasts';
  if (addSpeaker) return 'addSpeaker';
  if (search) return search.service || 'tunein';
  return undefined;
}

// Where the menu's rows go, the same from the drawer, the rail and the sidebar.
export function navTargets(layers: Layers): NavTargets {
  const {
    hide,
    setSearch,
    setAllRecent,
    setMediaServers,
    openMediaServers,
    setPodcasts,
    openPodcasts,
    openAddSpeaker,
    setAddSpeaker,
    showSettings,
    openSearch,
  } = layers;
  return {
    at: navAt(layers),
    onRecent: () => {
      hide('settings');
      setSearch(null);
      setAllRecent(false);
      setMediaServers(false);
      setPodcasts(false);
      setAddSpeaker(false);
    },
    onSpotify: () => openSearch({ service: 'spotify' }),
    onTuneIn: () => openSearch({}),
    onPodcasts: openPodcasts,
    onMediaServers: openMediaServers,
    onAddSpeaker: openAddSpeaker,
    onSettings: () => showSettings(null),
  };
}
