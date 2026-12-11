// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useId, type ReactElement } from 'react';
import { useDarkScheme } from '../../../ui/scheme';
import { Defs, St10, St20, St300, Wla } from './drawings';
import { modelKey } from './model';

export { modelKey };

// Our own drawings of the speakers seen from the front, for the speaker bar and card.
// They fill the box they are put in, and are lifted on the dark theme (drawings.tsx).
export function ModelArt({ model }: { readonly model?: string | undefined }): ReactElement {
  const k = modelKey(model);
  const id = useId().replace(/:/gu, '');
  const fill = (name: string) => `url(#${id}${name})`;
  const lifted = useDarkScheme();
  return (
    <svg viewBox="0 0 100 100" width="100%" height="100%" aria-hidden="true">
      <Defs id={id} lifted={lifted} />
      {k === 'st10' && <St10 fill={fill} lifted={lifted} />}
      {k === 'st20' && <St20 fill={fill} lifted={lifted} />}
      {k === 'st300' && <St300 fill={fill} lifted={lifted} />}
      {k === 'wla' && <Wla fill={fill} lifted={lifted} />}
    </svg>
  );
}
