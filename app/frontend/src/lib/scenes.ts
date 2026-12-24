// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { TranslateFn } from './i18n';
import type { Preset, Scene, SceneStart } from './types';

// What a preset with a scene on it has as its source, and the scene's id as its location.
export const SCENE = 'SCENE';
export const isScene = (preset: Pick<Preset, 'source'>): boolean => preset.source === SCENE;

interface Named {
  readonly id: string;
  readonly name: string;
}

// "Kitchen, Living room and Attic", in the page's language. Not Intl.ListFormat: Hermes, which
// runs the app, has none.
function listed(names: readonly string[], t: TranslateFn): string {
  const last = names.at(-1) ?? '';
  if (names.length < 2) return last;
  return t('sceneAnd', { first: names.slice(0, -1).join(', '), last });
}

// The speakers of a scene, by the names they have now, or that it is for all there are.
function where(scene: Scene, rooms: readonly Named[], t: TranslateFn): string {
  const parts = new Set(scene.rooms.map(({ id }) => id));
  if (rooms.length > 1 && rooms.every(({ id }) => parts.has(id))) return t('sceneEverywhere');
  return listed(
    scene.rooms.map(({ id, name }) => rooms.find((room) => room.id === id)?.name ?? name),
    t
  );
}

// One volume, or from the softest to the loudest.
function level({ rooms }: Scene): string {
  const levels = rooms.map(({ volume }) => volume);
  const [low, high] = [Math.min(...levels), Math.max(...levels)];
  return low === high ? String(low) : `${low}–${high}`;
}

// What a scene does, in a line: "Jazz · Kitchen and Living room · 24".
export const sceneLine = (scene: Scene, rooms: readonly Named[], t: TranslateFn): string =>
  [scene.item.name, where(scene, rooms, t), level(scene)].join(' · ');

// The same with room to spare: "Jazz · Kitchen and Living room · volume 24".
export const sceneSentence = (scene: Scene, rooms: readonly Named[], t: TranslateFn): string =>
  [scene.item.name, where(scene, rooms, t), t('volumeLevel', { n: level(scene) })].join(' · ');

// Which speakers a started scene goes without, and why; '' when it has them all.
export function sceneMissing(started: readonly SceneStart[], t: TranslateFn): string {
  const names = (state: SceneStart['state']) =>
    started
      .filter((room) => room.state === state)
      .map(({ name }) => name)
      .join(', ');
  const [offline, failed] = [names('offline'), names('failed')];
  return [offline && `${offline}: ${t('offline')}`, failed && `${failed}: ${t('sceneNotIn')}`]
    .filter(Boolean)
    .join('. ');
}
