// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { Scene, SceneStart } from '../types';
import { statusOf } from '../failure';
import { contract, getJSON, send, sendWithin } from './http';

// Starting a scene looks for its speakers, starts the music and brings each of them in; the
// speaker takes up to 25 s for that.
const SCENE_TIMEOUT_MS = 30000;

const path = (id: string): string => `/api/scenes/${encodeURIComponent(id)}`;

// The household's scenes, in the order they were made; list is null on a speaker whose
// SoundTap has none yet. null when the read failed.
export async function getScenes(speaker?: string): Promise<{ list: Scene[] | null } | null> {
  try {
    const { scenes } = await getJSON<{ scenes: Scene[] }>('/api/scenes', speaker);
    return { list: scenes };
  } catch (err) {
    return statusOf(err) === 404 ? { list: null } : null;
  }
}

// Each resolves to the scene as the speaker stored it.
export async function addScene(scene: Omit<Scene, 'id'>, speaker?: string): Promise<Scene> {
  return contract<Scene>(send('/api/scenes', 'POST', scene, speaker));
}

export async function putScene({ id, ...scene }: Scene, speaker?: string): Promise<Scene> {
  return contract<Scene>(send(path(id), 'PUT', scene, speaker));
}

export async function deleteScene(id: string, speaker?: string): Promise<unknown> {
  return send(path(id), 'DELETE', undefined, speaker);
}

// Starts a scene and says what became of each of its speakers.
export async function startScene(id: string, speaker?: string): Promise<SceneStart[]> {
  const started = sendWithin(`${path(id)}/start`, 'POST', { speaker, timeoutMs: SCENE_TIMEOUT_MS });
  return (await contract<{ rooms: SceneStart[] }>(started)).rooms;
}

// Puts a scene on a preset, which takes its name and picture.
export async function storeScenePreset(
  slot: number,
  { id, name }: Pick<Scene, 'id' | 'name'>,
  speaker?: string
): Promise<unknown> {
  return send(`/api/presets/${slot}`, 'PUT', { source: 'SCENE', location: id, name }, speaker);
}
