// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, type ReactElement } from 'react';
import {
  closeUpdateScreen,
  forgetRun,
  following,
  openUpdateScreen,
  shownProgress,
  useUpdateRun,
  useUpdateRuns,
  useUpdateScreen,
  type UpdateRun,
} from '../../../../hooks/updates';
import { refreshHeld } from '../../../../hooks/speaker/store';
import { speakerArg, type Room } from '../../../../hooks/useRooms';
import { useI18n } from '../../../../lib/i18n';
import { DockNotice } from '../../../molecules/DockNotice';
import { Updating } from './Updating';
import { reload, updateBringsUi } from '../../../../ui/reload';

// After a finished update this page still runs the old bundle; reload into the new one.
// Only while the update screen is on show: an owner busy with another speaker is not
// pulled away by it, and the screen they come back to reloads. Not while another speaker's
// update is still under way either: the page loaded anew would no longer follow it. The app
// carries its own UI and only says Done: its reload mounts the screens afresh, which find the
// same finished update on show and would start the app again every few seconds.
const RELOAD_MS = 2200;

const roomOf = (rooms: readonly Room[], speaker: string) =>
  rooms.find((r) => speakerArg(r) === speaker);

// The speakers whose update is still under way, in the household's order. One that is done
// has no notice: nothing says that an update has finished.
function underWay(rooms: readonly Room[], runs: ReadonlyMap<string, UpdateRun>) {
  return rooms
    .map((room) => ({ room, run: runs.get(speakerArg(room)) }))
    .filter((f): f is { room: Room; run: UpdateRun } => f.run?.phase === 'busy');
}

// Whether the update screen is on show: open for a speaker the page follows, once that
// speaker has taken the update on.
const onShow = (screen: string | null, run: UpdateRun | undefined): run is UpdateRun =>
  screen !== null && !!run && following(run) && run.stage !== null;

// The update screen of the speaker it is open for, over the app, while the page follows that
// speaker's update. Close leaves it for the app; the update goes on, and the notice on the
// dock or its Updates page bring it back.
export function UpdateScreen({
  rooms,
  onOther,
}: {
  readonly rooms: readonly Room[];
  // The speakers, to control another one meanwhile.
  readonly onOther?: () => void;
}): ReactElement | null {
  const speaker = useUpdateScreen();
  const run = useUpdateRun(speaker ?? '');
  const shown = onShow(speaker, run);
  const done = shown && run.phase === 'updated';
  const runs = useUpdateRuns();
  const othersBusy = [...runs.values()].some((r) => r.phase === 'busy');
  useEffect(() => {
    if (!done || othersBusy || !updateBringsUi()) return undefined;
    const id = setTimeout(() => reload(), RELOAD_MS);
    return () => clearTimeout(id);
  }, [done, othersBusy]);
  // In the app an update that finishes while its screen is closed is over at once, as Done
  // ends one on show: it leaves nothing behind. The web keeps it, so that the speaker's
  // Updates page shows its screen once more and loads the new UI.
  useEffect(() => {
    if (updateBringsUi()) return;
    for (const [other, r] of runs) {
      if (r.phase !== 'updated' || (other === speaker && shown)) continue;
      forgetRun(other);
      refreshHeld('version', other);
    }
  }, [runs, speaker, shown]);
  if (speaker === null || !shown || !run.stage) return null;
  const room = roomOf(rooms, speaker);
  // In the app a finished update is over once its screen closes: nothing loads anew to clear
  // it. Its Updates page reads the version it runs now.
  const close = () => {
    closeUpdateScreen();
    if (!done || updateBringsUi()) return;
    forgetRun(speaker);
    refreshHeld('version', speaker);
  };
  return (
    <Updating
      name={room?.name || 'SoundTap'}
      model={room?.model ?? ''}
      stage={run.stage}
      done={done}
      progress={shownProgress(run)}
      onClose={close}
      onOther={
        onOther &&
        (() => {
          close();
          onOther();
        })
      }
    />
  );
}

// "Update · Kitchen · 42% done": how far a speaker's update is.
function useUpdateLine(): (name: string, run: UpdateRun) => string {
  const { t } = useI18n();
  return (name, run) => {
    const progress = shownProgress(run);
    const how = progress === null ? '' : t('updatingProgress', { percent: progress });
    return [t('updatingEyebrow', { name }), how].filter(Boolean).join(' · ');
  };
}

// Whether the notice below has an update to show: it goes before any other over the dock.
export const useUpdateNotice = (rooms: readonly Room[]): boolean =>
  underWay(rooms, useUpdateRuns()).length > 0;

// The way back to the update screen while it is closed: a small notice over the dock with
// the speaker and how far it is, on every page, while the update is under way. A tap opens
// the screen again.
export function UpdateNotice({ rooms }: { readonly rooms: readonly Room[] }): ReactElement | null {
  const runs = useUpdateRuns();
  const screen = useUpdateScreen();
  const line = useUpdateLine();
  const first = underWay(rooms, runs).at(0);
  if (!first || onShow(screen, screen === null ? undefined : runs.get(screen))) return null;
  const { room, run } = first;
  return (
    <DockNotice icon="spinner" onPress={() => openUpdateScreen(speakerArg(room))}>
      {line(room.name, run)}
    </DockNotice>
  );
}
