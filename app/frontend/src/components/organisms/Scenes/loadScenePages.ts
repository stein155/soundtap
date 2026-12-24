// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy, useEffect, type ComponentType } from 'react';
import type { ScenePages as Pages } from './ScenePages';

type Props = Parameters<typeof Pages>[0];

// Back to Home, where the scenes are, when the page's script does not come.
function Back({ onPlace }: Props): null {
  useEffect(() => onPlace(null), [onPlace]);
  return null;
}

// The pages about a scene load when one is first opened (loadScenePages.native.ts: the app has
// them on board).
export const ScenePages = lazy(async (): Promise<{ default: ComponentType<Props> }> =>
  import('./ScenePages').then(
    (m) => ({ default: m.ScenePages }),
    () => ({ default: Back })
  )
);
