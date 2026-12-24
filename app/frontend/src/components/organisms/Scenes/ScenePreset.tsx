// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { Icon } from '../../atoms/Icon';
import { Art, artLook } from '../../molecules/Art';
import { SetMenu } from '../../molecules/SetMenu';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import { logoURL } from '../../../lib/artwork';
import { useI18n, type TranslateFn } from '../../../lib/i18n';
import { isScene, sceneSentence } from '../../../lib/scenes';
import type { Preset, Scene } from '../../../lib/types';
import { useAnnounce } from '../../../ui/announce';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { useRun } from '../settings/AlarmSettings/useRun';
import { e } from './pageLook';
import { Page, type PageProps } from './parts';

const ACROSS = 3;
const SLOTS = [1, 2, 3, 4, 5, 6] as const;

// What is on a preset, in words, and that as the button's name: 'loading' while the speaker
// has not said.
function wordsOf(preset: Preset | null | 'loading', slot: number, t: TranslateFn) {
  if (preset !== null && preset !== 'loading')
    return { now: preset.name, label: t('sceneSlot', { slot, name: preset.name }) };
  const now = t(preset === null ? 'presetOpen' : 'loading');
  return { now, label: `${t('presetNumber', { slot })}, ${now}` };
}

// One preset: its number and what it plays now, or in black the scene that is to go on it.
function Slot({
  slot,
  preset,
  taking,
  speaker,
  onPress,
}: {
  readonly slot: number;
  readonly preset: Preset | null | 'loading';
  // The scene's name while this is the one it goes on.
  readonly taking: string | null;
  readonly speaker: string;
  readonly onPress: () => void;
}): ReactElement {
  const { t } = useI18n();
  const on = taking !== null;
  const stored = preset === 'loading' ? null : preset;
  const { now, label } = wordsOf(preset, slot, t);
  return (
    <Tap
      label={label}
      role="checkbox"
      checked={on}
      disabled={preset === 'loading'}
      onPress={onPress}
      style={[e.slot, slot % ACROSS > 0 && e.right, slot > ACROSS && e.below, on && e.on]}
      hoveredStyle={!on && e.hovered}
      pressedStyle={on ? e.dim : e.pressed}
    >
      <Text style={[e.num, on && e.inkOn]}>{slot}</Text>
      {stored ? (
        <Art src={logoURL(stored, speaker)} name={stored.name} look={artLook.slot} />
      ) : (
        <View aria-hidden style={e.empty} />
      )}
      <Text numberOfLines={2} style={[e.slotName, !stored && e.open, on && e.inkOn]}>
        {taking ?? now}
      </Text>
      {stored && isScene(stored) && !on && <Text style={e.slotSub}>{t('scene')}</Text>}
    </Tap>
  );
}

// The scene that is kept, with the way to start it.
function Kept({
  scene,
  made,
  selected: { rooms, speaker },
  onStart,
}: Pick<Props, 'scene' | 'made' | 'selected' | 'onStart'>): ReactElement {
  const { t } = useI18n();
  const { name, item } = scene;
  return (
    <View style={e.kept}>
      <View style={e.head}>
        <Art
          src={logoURL(
            { logo: item.art, tuneInId: item.source === 'TUNEIN' ? item.location : null },
            speaker
          )}
          name={item.name}
          look={artLook.preset}
        />
        <View style={e.text}>
          <Text style={e.title}>{name}</Text>
          <Text style={e.line}>{sceneSentence(scene, rooms, t)}</Text>
        </View>
        {made && (
          <Icon.check
            aria-hidden="true"
            width={28}
            height={28}
            strokeWidth={3}
            style={{ display: 'block', color: color.good }}
          />
        )}
      </View>
      <Button variant="ghost" onPress={onStart}>
        {t('sceneStartNow')}
      </Button>
    </View>
  );
}

// What putting the scene on a preset does, and how to leave that preset alone.
function hintOf(scene: Scene, slot: number | null, { live }: SelectedRoom, t: TranslateFn): string {
  if (slot === null) return t('scenePresetHint');
  const old = live.presets[slot - 1] ?? null;
  const same = old !== null && isScene(old) && old.location === scene.id;
  const goes = old && !same ? `${t('sceneTakes', { name: old.name, slot })} ` : '';
  return goes + t('sceneAgain');
}

interface Props extends PageProps {
  readonly scene: Scene;
  // Right after it was made.
  readonly made: boolean;
  readonly onStart: () => void;
  // Rejects with the speaker's reason when it refuses.
  readonly onStore: (slot: number) => Promise<void>;
}

// A scene that is kept: start it, or put it on a preset too, right after it was made or later.
// A tap on a preset only chooses it; the button at the foot puts the scene there.
export function ScenePreset({
  scene,
  made,
  title,
  onMenu,
  onClose,
  selected,
  onStart,
  onStore,
}: Props): ReactElement {
  const { t } = useI18n();
  const { busy, error, run } = useRun();
  const { speaker, live } = selected;
  // On whose presets, too: another speaker has others.
  const [chosen, setChosen] = useState<{ speaker: string; slot: number } | null>(null);
  const slot = chosen?.speaker === speaker ? chosen.slot : null;
  useAnnounce(title);
  return (
    <Page
      title={title}
      onMenu={onMenu}
      onBack={onClose}
      done={slot === null ? t('done') : t('sceneOnPreset', { slot })}
      busy={busy}
      error={error}
      onDone={() => {
        if (slot === null) onClose();
        else run(async () => onStore(slot), onClose);
      }}
    >
      <Kept scene={scene} made={made} selected={selected} onStart={onStart} />
      <SetMenu title={t('scenePreset')} note={hintOf(scene, slot, selected, t)}>
        <View aria-busy={live.loading || undefined} style={e.grid}>
          {SLOTS.map((one) => (
            <Slot
              key={one}
              slot={one}
              preset={live.loading ? 'loading' : (live.presets[one - 1] ?? null)}
              taking={one === slot ? scene.name : null}
              speaker={speaker}
              onPress={() => setChosen(one === slot ? null : { speaker, slot: one })}
            />
          ))}
        </View>
      </SetMenu>
    </Page>
  );
}
