// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Animated, Text, View } from 'react-native';
import { useBreathe } from '../../../ui/motion';
import { CopyPresets } from './CopyPresets';
import { Favorites, type FavoriteActions } from './Favorites';
import { useI18n } from '../../../lib/i18n';
import { isScene } from '../../../lib/scenes';
import { activePresetIndex, rowState, type RowState } from '../../../lib/station';
import type { Room } from '../../../hooks/useRooms';
import type { Player, Preset } from '../../../lib/types';
import { p } from './look';
import { EmptyPreset, PageHead, PresetRow, SectionBar, SheetList } from './parts';

const NO_ROOMS: readonly Room[] = [];

export interface PresetsProps {
  readonly close: () => void;
  readonly presets: (Preset | null)[];
  readonly player: Player;
  readonly loading: boolean;
  readonly speaker: string;
  readonly canStore: boolean;
  // The id of the scene that is starting, '' when none is: its preset shows it.
  readonly startingScene?: string;
  readonly onPlay: (slot: number) => void;
  // What a long press in a browse list holds: a tap on a slot stores it there.
  readonly saving: string | null;
  readonly onSave: (slot: number) => void;
  readonly onStore: (slot: number) => void;
  // Left out while something is held that cannot be the favorite (a podcast).
  readonly favorites: FavoriteActions | null;
  // The other speakers, which these presets can be copied to.
  readonly others?: readonly Room[];
}

// The six places while they load: the slot's number, a grey tile and two grey lines, as on
// the design's "Presets laden"; they breathe while they wait.
const GHOST_WIDTHS = ['56%', '44%', '64%', '48%', '60%', '40%'] as const;

function PresetSkeletons({ count }: { readonly count: number }) {
  const breathe = useBreathe(1800);
  return (
    <Animated.View aria-hidden style={breathe}>
      {Array.from({ length: count }, (_, i) => (
        <View key={i} style={[p.skeleton, i > 0 && p.between]}>
          <Text style={[p.num, p.ghost]}>{i + 1}</Text>
          <View style={p.ghostTile} />
          <View style={p.ghostText}>
            <View style={[p.ghostBar, { width: GHOST_WIDTHS[i % GHOST_WIDTHS.length] ?? '50%' }]} />
            <View style={[p.ghostBar, p.ghostSub]} />
          </View>
        </View>
      ))}
    </Animated.View>
  );
}

// The six presets, or their places while they load.
function PresetList({
  presets,
  loading,
  row,
}: {
  readonly presets: (Preset | null)[];
  readonly loading: boolean;
  readonly row: (preset: Preset | null, i: number) => ReactElement;
}) {
  return (
    <View
      role="list"
      aria-labelledby="pbar-presets"
      aria-busy={loading || undefined}
      style={p.rows}
    >
      {loading ? (
        <PresetSkeletons count={presets.length} />
      ) : (
        presets.map((preset, i) => row(preset, i))
      )}
    </View>
  );
}

// What a preset's row shows of it. A scene that starts plays on its speakers only later.
function stateOf(
  preset: Preset | null,
  active: boolean,
  startingScene: string,
  { status }: Player
): RowState {
  if (preset && isScene(preset) && preset.location === startingScene) return 'starting';
  return active ? rowState(status) : 'idle';
}

// The selected room's six presets and its favorite: tap one to play it.
export function Presets({
  close,
  presets,
  player,
  loading,
  speaker,
  canStore,
  startingScene = '',
  onPlay,
  saving,
  onSave,
  onStore,
  favorites,
  others = NO_ROOMS,
}: PresetsProps): ReactElement {
  const { t } = useI18n();
  const [emptyTapped, setEmptyTapped] = useState(false);
  // One active slot, resolved once: a loose name match must never light up several.
  const active = activePresetIndex(presets, player.station);
  const hint = saving ? `${t('spotifySaveTo')}: ${saving}` : null;
  return (
    <>
      <PageHead close={close} />
      <SheetList>
        {Boolean(hint) && (
          <Text role="status" style={p.hint}>
            {hint}
          </Text>
        )}
        <SectionBar id="pbar-presets" title={t('yourStations')} />
        <PresetList
          presets={presets}
          loading={loading}
          row={(preset, i) => {
            const slot = i + 1;
            return (
              <PresetRow
                key={slot}
                slot={slot}
                preset={preset}
                speaker={speaker}
                state={stateOf(preset, i === active, startingScene, player)}
                focusFirst={i === Math.max(active, 0)}
                canStore={canStore && !saving}
                onPlay={() => {
                  if (saving) onSave(slot);
                  else onPlay(slot);
                  close();
                }}
                onEmpty={() => {
                  if (!saving) {
                    setEmptyTapped(true);
                    return;
                  }
                  onSave(slot);
                  close();
                }}
                onStore={() => onStore(slot)}
              />
            );
          }}
        />
        {!saving && !loading && <CopyPresets presets={presets} rooms={others} />}
        {favorites && (
          <Favorites
            {...{ ...favorites, speaker, close }}
            canAdd={canStore && favorites.canAdd !== false}
            saving={!!saving}
          />
        )}
      </SheetList>
      <EmptyPreset open={emptyTapped} onClose={() => setEmptyTapped(false)} />
    </>
  );
}
