// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { logoURL } from '../../../lib/artwork';
import { useI18n } from '../../../lib/i18n';
import type { Scene } from '../../../lib/types';
import { glyph, rl } from '../HomeContent/look';
import { Action, ActionsHead } from '../HomeContent/actions';

// What can be done with a scene, in a sheet from the bottom.
export function SceneActions({
  scene,
  line,
  speaker,
  onStart,
  onEdit,
  onPreset,
  onDelete,
  onClose,
}: {
  readonly scene: Scene;
  readonly line: string;
  readonly speaker: string;
  readonly onStart: () => void;
  readonly onEdit: () => void;
  readonly onPreset: () => void;
  readonly onDelete: () => void;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { name, item } = scene;
  const tuneInId = item.source === 'TUNEIN' ? item.location : null;
  return (
    <>
      <ActionsHead
        src={logoURL({ logo: item.art, tuneInId }, speaker)}
        name={name}
        sub={line}
        onClose={onClose}
      />
      <View style={rl.actions}>
        <Action icon={(c) => <Icon.play {...glyph(22, c)} />} onPress={onStart}>
          {t('sceneStartNow')}
        </Action>
        <Action icon={(c) => <Icon.pencil {...glyph(22, c)} />} more onPress={onEdit}>
          {t('alarmChange')}
        </Action>
        <Action icon={(c) => <Icon.presets {...glyph(22, c)} />} more onPress={onPreset}>
          {t('presetPut')}
        </Action>
        <Action icon={(c) => <Icon.trash {...glyph(22, c)} />} danger onPress={onDelete}>
          {t('sceneDelete')}
        </Action>
      </View>
    </>
  );
}
