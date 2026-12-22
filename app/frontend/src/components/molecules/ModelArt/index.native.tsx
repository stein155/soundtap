// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The same drawings as index.tsx, drawn with react-native-svg in the app.
import { useId, type ReactNode } from 'react';
import { useDarkScheme } from '../../../ui/scheme';
import { nativeSvg } from '../../../ui/svg.native';
import { Defs, St10, St20, St300, Wla } from './drawings';
import { modelKey } from './model';

export function ModelArt({ model }: { readonly model?: string | undefined }): ReactNode {
  const k = modelKey(model);
  const id = useId().replace(/[^a-zA-Z0-9]/gu, '');
  const fill = (name: string) => `url(#${id}${name})`;
  const lifted = useDarkScheme();
  return nativeSvg(
    <svg viewBox="0 0 100 100" width="100%" height="100%">
      <Defs id={id} lifted={lifted} />
      {k === 'st10' && <St10 fill={fill} lifted={lifted} />}
      {k === 'st20' && <St20 fill={fill} lifted={lifted} />}
      {k === 'st300' && <St300 fill={fill} lifted={lifted} />}
      {k === 'wla' && <Wla fill={fill} lifted={lifted} />}
    </svg>
  );
}
