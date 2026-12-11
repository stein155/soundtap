// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Icon } from '../../../atoms/Icon';
import { Button } from '../../../atoms/Button';
import { ProgressRing } from '../../../molecules/ProgressRing';
import { modelKey } from '../../../molecules/ModelArt/model';
import type { UpdateStage } from '../../../../hooks/updates';
import { useI18n, type I18nKey } from '../../../../lib/i18n';
import { Overlay } from '../../../../ui/Overlay';
import { paragraph } from '../../../../ui/roles';
import { Tap } from '../../../../ui/Tap';
import { color } from '../../../../ui/tokens';
import { look } from './look';
import { reload, updateBringsUi } from '../../../../ui/reload';

// What happens now, in one line. Downloading and installing are one step from outside: the
// speaker installs as soon as it has the update.
const STATUS: Record<UpdateStage, I18nKey> = {
  download: 'updatingInstall',
  restart: 'updatingRestart',
  check: 'updatingCheck',
};

// The bar: which speaker updates, and Close, as on the other full pages.
function Bar({ name, onClose }: { readonly name: string; readonly onClose: () => void }) {
  const { t } = useI18n();
  return (
    <View style={look.topLine}>
      <Text role="heading" aria-level={1} style={look.heading}>
        {t('updatingHeader', { name })}
      </Text>
      <Tap label={t('close')} onPress={onClose} style={look.close}>
        <Icon.close width={22} height={22} style={{ display: 'block', color: color.ink }} />
      </Tap>
    </View>
  );
}

// The page over the app while a speaker updates itself (design 26B): the speaker in a ring
// that fills as far as the speaker says it is (and turns while it cannot say: no number is
// made up), what happens now, and to keep it on the power. Once the new version answers it
// checks in and the page reloads into it (or now, on request). The update goes on without
// it: Close (or Escape, or the phone's back) leaves the page for the rest of the app, and
// Choose another speaker goes on to the speakers.
// Done: the web loads the page anew for the speaker's new UI; the app, which carries its own,
// just closes.
function DoneButton({ onClose }: { readonly onClose: () => void }): ReactElement {
  const { t } = useI18n();
  return updateBringsUi() ? (
    <Button variant="stockholm" onPress={() => reload()}>
      {t('reloadNow')}
    </Button>
  ) : (
    <Button variant="stockholm" onPress={onClose}>
      {t('done')}
    </Button>
  );
}

export function Updating({
  name,
  model,
  stage,
  done,
  progress = null,
  onClose,
  onOther,
}: {
  readonly name: string;
  readonly model: string;
  readonly stage: UpdateStage;
  readonly done: boolean;
  readonly progress?: number | null;
  readonly onClose: () => void;
  readonly onOther?: (() => void) | undefined;
}): ReactElement {
  const { t } = useI18n();
  // Under way: the step's name goes on (the design's ellipsis); done, the check is.
  const status = done ? t('updatingCheck') : `${t(STATUS[stage])}…`;
  return (
    <Overlay label={t('updatingTitle')} onClose={onClose}>
      <View style={look.head}>
        <Bar name={name} onClose={onClose} />
      </View>
      <View style={look.hero}>
        <ProgressRing
          model={model}
          percent={done ? 100 : progress}
          eyebrow={model ? `${name} · ${model}` : name}
          status={status}
          label={t('updatingTitle')}
        >
          <Text style={look.bold}>{t('updatingPower')}</Text> {t('updatingBody')}
        </ProgressRing>
        {/* Stock warns of it: the soundbar's last step can sit a while before it moves on. */}
        {modelKey(model) === 'st300' && (
          <Text {...paragraph} style={look.stepNote}>
            {t('updatingSt300')}
          </Text>
        )}
      </View>
      <View style={look.actions}>
        {done && <DoneButton onClose={onClose} />}
        {onOther && (
          <Button variant="ghost" style={look.other} onPress={onOther}>
            {t('offlineOther')}
          </Button>
        )}
      </View>
    </Overlay>
  );
}
