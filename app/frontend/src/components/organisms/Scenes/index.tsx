// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { Spinner } from '../../atoms/Spinner';
import { SectionRow } from '../../molecules/Rail';
import { r } from '../../molecules/Rail/look';
import type { Notify } from '../../../hooks/useErrorReporter';
import type { Playback } from '../../../hooks/usePlayback';
import { useScenes } from '../../../hooks/useScenes';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import { useI18n } from '../../../lib/i18n';
import { sceneLine } from '../../../lib/scenes';
import type { Scene } from '../../../lib/types';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { isTV } from '../../../ui/tv';
import { Grid } from './Grid';
import { ScenesLoading } from './Loading';
import { colourOf, glyph, h } from './look';
import type { ScenePlace } from './place';
import { SceneSheets } from './Sheets';

// What a card shows of what its scene plays; anything else is radio.
const GLYPHS: Partial<Record<string, typeof Icon.radio>> = {
  SPOTIFY: Icon.note,
  PODCAST: Icon.podcast,
};

// One scene: a tap starts it, a long press (or the ⋯ the keyboard finds) opens what else can
// be done with it.
function SceneCard({
  scene,
  line,
  starting,
  onStart,
  onMore,
}: {
  readonly scene: Scene;
  readonly line: string;
  readonly starting: boolean;
  readonly onStart: () => void;
  readonly onMore: () => void;
}): ReactElement {
  const { t } = useI18n();
  const Glyph = GLYPHS[scene.item.source] ?? Icon.radio;
  return (
    <>
      <Tap
        onPress={onStart}
        onLongPress={onMore}
        busy={starting}
        style={[h.card, { backgroundColor: colourOf(scene.id) }]}
        pressedStyle={h.pressed}
        tvFocus="tile"
      >
        <View aria-hidden style={h.sign}>
          {starting ? <Spinner light /> : <Glyph {...glyph} />}
        </View>
        <View style={h.text}>
          <Text numberOfLines={3} style={h.name}>
            {scene.name}
          </Text>
          <Text style={h.line}>{line}</Text>
        </View>
      </Tap>
      <Tap
        label={t('moreFor', { name: scene.name })}
        popup="dialog"
        onPress={onMore}
        style={[r.more, isTV() && r.shown]}
        focusStyle={r.shown}
      >
        <Icon.dots width={18} height={18} style={{ display: 'block', color: color.ink2 }} />
      </Tap>
    </>
  );
}

// The household's scenes on Home, and the way to a new one: grey cards until the speaker
// answered, and nothing on one whose SoundTap has no scenes yet.
export function Scenes({
  selected,
  playback: { playScene, startingScene },
  notify,
  onOpen,
}: {
  readonly selected: SelectedRoom;
  readonly playback: Pick<Playback, 'playScene' | 'startingScene'>;
  readonly notify: Notify;
  readonly onOpen: (place: ScenePlace) => void;
}): ReactElement | null {
  const { t } = useI18n();
  const { list, remove } = useScenes(selected.speaker);
  const [more, setMore] = useState<Scene | null>(null);
  // Another speaker of the household has as many, most likely: the page stays as high.
  const [count, setCount] = useState(2);
  if (list && list.length > 0 && list.length !== count) setCount(list.length);
  if (list === undefined) return <ScenesLoading cards={count} />;
  if (list === null) return null;

  const start = (scene: Scene) => {
    void playScene(scene);
  };
  return (
    <View role="region" aria-labelledby="home-scenes">
      <SectionRow
        id="home-scenes"
        title={t('scenes')}
        action={{ label: t('sceneNew'), onPress: () => onOpen({ kind: 'edit', scene: null }) }}
      />
      {list.length === 0 ? (
        <View style={h.intro}>
          <Text {...paragraph} style={h.introText}>
            {t('sceneIntro')}
          </Text>
        </View>
      ) : (
        <Grid
          labelledBy="home-scenes"
          cards={list.map((scene) => (
            <SceneCard
              key={scene.id}
              scene={scene}
              line={sceneLine(scene, selected.rooms, t)}
              starting={startingScene === scene.id}
              onStart={() => start(scene)}
              onMore={() => setMore(scene)}
            />
          ))}
        />
      )}
      <SceneSheets
        scene={more}
        onClose={() => setMore(null)}
        selected={selected}
        onOpen={onOpen}
        onStart={start}
        onRemove={(scene) => {
          void remove(scene).catch(() => notify(t('sceneDeleteFailed', { name: scene.name })));
        }}
      />
    </View>
  );
}
