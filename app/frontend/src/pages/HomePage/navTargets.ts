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
  return {
    at: navAt(layers),
    onRecent: layers.goHome,
    onSpotify: () => layers.openSearch({ service: 'spotify' }),
    onTuneIn: () => layers.openSearch({}),
    onPodcasts: layers.openPodcasts,
    onMediaServers: layers.openMediaServers,
    onAddSpeaker: layers.openAddSpeaker,
    onSettings: () => layers.showSettings(null),
  };
}
