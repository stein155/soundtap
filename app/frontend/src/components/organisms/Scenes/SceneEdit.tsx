// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Checkbox } from '../../atoms/Checkbox';
import { Hint } from '../../atoms/Hint';
import { Icon } from '../../atoms/Icon';
import { TextField } from '../../atoms/TextField';
import { Art, artLook } from '../../molecules/Art';
import { useDiscardConfirm } from '../../molecules/ConfirmSheet';
import { LabeledField } from '../../molecules/LabeledField';
import { SetMenu } from '../../molecules/SetMenu';
import { VolumeSlider } from '../../molecules/VolumeSlider';
import { logoURL } from '../../../lib/artwork';
import { useI18n } from '../../../lib/i18n';
import type { AlarmItem, Scene } from '../../../lib/types';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { isTV } from '../../../ui/tv';
import { useRun } from '../settings/AlarmSettings/useRun';
import { serviceName } from '../SearchSheet/useFindItem';
import type { Part } from './draft';
import { e } from './pageLook';
import { Page, type PageProps } from './parts';
import { useDraft, type Draft } from './useDraft';
import { WhatPick } from './WhatPick';

// The speaker keeps no more of a name.
const NAME_LENGTH = 64;

// What plays, and the way to something else.
function WhatRow({
  item,
  speaker,
  onPress,
}: {
  readonly item: AlarmItem | null;
  readonly speaker: string;
  readonly onPress: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <Tap onPress={onPress} style={e.row} hoveredStyle={e.hovered} pressedStyle={e.pressed}>
      {item && (
        <Art
          src={logoURL(
            { logo: item.art, tuneInId: item.source === 'TUNEIN' ? item.location : null },
            speaker
          )}
          name={item.name}
          look={artLook.slot}
        />
      )}
      <View style={e.text}>
        <Text numberOfLines={1} style={e.name}>
          {item ? item.name : t('alarmWhatTitle')}
        </Text>
        {item && <Text style={e.sub}>{serviceName(item, t)}</Text>}
      </View>
      <View aria-hidden>
        <Icon.chevron
          width={18}
          height={18}
          strokeWidth={2}
          style={{ display: 'block', color: color.ink3 }}
        />
      </View>
    </Tap>
  );
}

// A speaker: whether it takes part, and how loud.
function RoomRow({
  part: { name, on, away, volume },
  onChange,
}: {
  readonly part: Part;
  readonly onChange: (to: Pick<Part, 'on' | 'volume'>) => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <View style={e.room}>
      <Tap
        role="checkbox"
        checked={on}
        onPress={() => onChange({ on: !on, volume })}
        style={[e.row, e.check]}
        hoveredStyle={e.hovered}
        pressedStyle={e.pressed}
      >
        <Checkbox checked={on} strong />
        <View style={e.text}>
          <Text numberOfLines={1} style={e.name}>
            {name}
          </Text>
          {away && <Text style={e.sub}>{t('offline')}</Text>}
        </View>
        {!on && <Text style={e.out}>{t('sceneNotIn')}</Text>}
      </Tap>
      {on && (
        <View style={[e.level, isTV() && e.wideLevel]}>
          <VolumeSlider
            showValue
            look="member"
            label={`${name} ${t('volume')}`}
            value={volume}
            onChange={(next) => onChange({ on, volume: next })}
          />
        </View>
      )}
    </View>
  );
}

interface Props extends PageProps {
  // null for a new one.
  readonly scene: Scene | null;
  // Holds the question to answer before another page takes the place of this one.
  readonly askFirst: (ask: ((go: () => void) => void) | null) => void;
  // Rejects with the speaker's reason when it refuses.
  readonly onSave: (scene: Scene) => Promise<void>;
}

// Asks before what was changed here is dropped, also when the menu goes to another page.
function useAsk(dirty: boolean, askFirst: Props['askFirst']): ReturnType<typeof useDiscardConfirm> {
  const { ask, sheet } = useDiscardConfirm(dirty);
  const question = useEffectEvent(ask);
  useEffect(() => {
    askFirst((go) => question(go));
    return () => askFirst(null);
  }, [askFirst]);
  return { ask, sheet };
}

// The scene itself: its name, what plays, and where and how loud.
function Fields({
  draft: { name, setName, item, parts, setPart },
  speaker,
  onWhat,
}: {
  readonly draft: Draft;
  readonly speaker: string;
  readonly onWhat: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <View style={e.field}>
        <LabeledField id="scene-name" label={t('name')}>
          <TextField
            id="scene-name"
            value={name}
            maxLength={NAME_LENGTH}
            placeholder={t('sceneNamePlaceholder')}
            onChangeText={setName}
          />
        </LabeledField>
      </View>
      <SetMenu title={t('sceneWhat')}>
        <WhatRow item={item} speaker={speaker} onPress={onWhat} />
      </SetMenu>
      <SetMenu title={t('sceneWhere')}>
        {parts.map((part) => (
          <RoomRow key={part.id} part={part} onChange={(to) => setPart(part.id, to)} />
        ))}
      </SetMenu>
      <Hint>{t('sceneHint')}</Hint>
    </>
  );
}

// A scene to make or change. A new one starts from what plays now, on the speakers that play
// it; what it plays is chosen one level deeper.
export function SceneEdit({
  scene: stored,
  title,
  onMenu,
  onClose,
  selected,
  askFirst,
  onSave,
}: Props): ReactElement {
  const { t } = useI18n();
  const { busy, error, run } = useRun();
  const draft = useDraft(stored, selected);
  const { ask, sheet } = useAsk(draft.dirty, askFirst);
  const [picking, setPicking] = useState(false);
  const { item, setItem, scene } = draft;
  const back = () => setPicking(false);
  const save = () => {
    if (scene) run(async () => onSave(scene));
  };
  return (
    <>
      <Page
        level={picking ? 'what' : 'scene'}
        title={picking ? t('sceneWhat') : title}
        onMenu={onMenu}
        onBack={picking ? back : () => ask(onClose)}
        done={t(picking ? 'done' : 'sceneSave')}
        disabled={picking ? !item : !scene}
        busy={busy}
        error={picking ? '' : error}
        onDone={picking ? back : save}
      >
        {picking ? (
          <WhatPick selected={selected} item={item} onPick={setItem} />
        ) : (
          <Fields draft={draft} speaker={selected.speaker} onWhat={() => setPicking(true)} />
        )}
      </Page>
      {sheet}
    </>
  );
}
