// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import type { IconName } from '../../components/atoms/Icon';
import { ListLoading } from '../../components/molecules/SheetLoading';
import { Sheet } from '../../components/molecules/Sheet';
import { TopBar } from '../../components/organisms/TopBar';
import { useI18n, type TranslateFn } from '../../lib/i18n';
import { sceneTitle } from '../../components/organisms/Scenes/place';
import type { Layers } from './useLayers';

// What the page about to show calls itself: its bar's icon and title.
function titleOf(
  layers: Layers,
  t: TranslateFn
): {
  icon?: IconName | null;
  title: string;
} {
  if (layers.open.settings) return { icon: 'settings', title: t('settings') };
  if (layers.mediaServers) return { icon: 'folder', title: t('page_mediaservers') };
  if (layers.podcasts) return { icon: 'podcast', title: t('podTitle') };
  if (layers.scene) return { icon: null, title: sceneTitle(layers.scene, t) };
  if (layers.allRecent) return { title: t('recentlyPlayed') };
  if (layers.search?.service === 'spotify') return { icon: 'spotifyMark', title: 'Spotify' };
  return { icon: 'tuneinMark', title: 'TuneIn' };
}

// A main page the first time it opens, while its code loads: its own bar over grey rows,
// so the app keeps its frame instead of a ring on a blank page.
export function PageLoading({ layers }: { readonly layers: Layers }): ReactElement {
  const { t } = useI18n();
  const { icon, title } = titleOf(layers, t);
  return (
    <Sheet
      label={title}
      bar={
        <TopBar
          onMenu={() => layers.show('drawer')}
          onPresets={() => layers.show('presets')}
          icon={icon}
          title={title}
        />
      }
    >
      <ListLoading />
    </Sheet>
  );
}
