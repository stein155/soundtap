// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getVersion, startCoreUpdate } from '../lib/api';
import { getInstallFailures } from '../lib/api/health';
import { noConnection } from '../lib/base';
import { codeOf, reportReason, statusOf } from '../lib/failure';
import { updateFailure } from './trials';
import { useI18n, type TranslateFn } from '../lib/i18n';
import type { VersionInfo } from '../lib/types';
import {
  isCurrentRun,
  nextRun,
  openUpdateScreen,
  runOf,
  schedule,
  setRun,
  shownProgress,
  useUpdateRun,
  type UpdatePhase,
  type UpdateRun,
  type UpdateStage,
} from './updates';

// How often the page asks whether the speaker is back, and for how long at most.
export const UPDATE_POLL_MS = 4000;
export const UPDATE_MAX_POLLS = (11 * 60_000) / UPDATE_POLL_MS;

// The speaker answers POST /api/update once the new slot is written and selected, and
// restarts into it on its own a moment later (ADR 0048). It is away while it restarts and
// answers again on the new Core.
const FIRST_POLL_MS = 6000;

// What the page knows of an update the speaker took on: whether it said how far it was once
// (it has the update in hand), how many failed installs it counted before the update, null
// when it does not say, and whether the page follows it to its restart (waitForCore reads the
// progress from then on).
interface Took {
  update: boolean;
  failures: number | null;
  followed: boolean;
}

// How far the speaker says it is while the request stays open (it downloads and writes the
// release meanwhile): GET /api/version's updateProgress, null when it does not say.
function watchProgress(speaker: string, attempt: number): Took {
  const took: Took = { update: false, failures: null, followed: false };
  const watching = () => {
    const now = runOf(speaker);
    return (
      !took.followed &&
      isCurrentRun(speaker, attempt) &&
      now.phase === 'busy' &&
      now.stage === 'download'
    );
  };
  const tick = async () => {
    if (!watching()) return;
    const v = await getVersion(speaker);
    if (!watching()) return;
    if (typeof v?.updateProgress === 'number') took.update = true;
    setRun(speaker, { progress: v?.updateProgress ?? null });
    schedule(speaker, tick, UPDATE_POLL_MS);
  };
  schedule(speaker, tick, UPDATE_POLL_MS / 2);
  return took;
}

// Whether a speaker that answers with version os runs the new Core: the one on offer (target), or
// another than the one it ran (from, when known), since the speaker installs the newest
// release it finds when asked.
const newCore = (os: string, target: string, from: string): boolean =>
  os !== '' && (os === target || (from !== '' && os !== from));

// Whether the install failed on a speaker that answers v with no install under way: it counts
// more failed installs than before the update. Never on a speaker that does not count them.
async function failedSince(speaker: string, took: Took, v: VersionInfo): Promise<boolean> {
  if (took.failures === null || typeof v.updateProgress === 'number') return false;
  const now = await getInstallFailures(speaker);
  return typeof now === 'number' && now > took.failures;
}

// A gateway's answer: the speaker could not fetch the release, or, to a retry that reached it
// after its restart, could not yet (its clock not set, the release list out of reach), or the
// speaker that proxies a request to it lost its link to it.
const gateway = (err: unknown): boolean => [502, 503].includes(statusOf(err) ?? 0);

// The update the page follows: the speaker, the version on offer (target), the one it ran (from,
// when known) and the page's language.
interface Wanted {
  speaker: string;
  target: string;
  from: string;
  t: TranslateFn;
}

// How many reads it is since the speaker last did not answer, after read v: 0 while it has not
// gone, and again once it says how far its install is.
function awayAfter(away: number, v: VersionInfo | null): number {
  if (typeof v?.updateProgress === 'number') return 0;
  if (!v) return 1;
  return away > 0 ? away + 1 : 0;
}

// Whether read v shows the speaker on the new Core.
const onNewCore = (v: VersionInfo, away: number, { target, from }: Wanted): boolean =>
  v.os === target || (away > 0 && newCore(v.os, target, from));

// Whether the install failed after read v: back from its restart on the release it ran in two
// reads in a row, or one more failed install counted by a speaker that never left.
async function failedAfter(
  away: number,
  v: VersionInfo | null,
  speaker: string,
  took: Took
): Promise<boolean> {
  return away > 2 || (away === 0 && v !== null && (await failedSince(speaker, took, v)));
}

// Done once the speaker answers on the new Core: the one on offer, or a newer one, since the
// speaker installs the newest release it finds when asked, which may have come out after the
// card was drawn. One that came back from its restart on the version it ran, in two reads in a
// row (the first can fall in the moment between its answer and its restart), fell back to it,
// and one that never left and counts one more failed install than before failed there. A
// speaker that says how far its install is still installs: a read without answer before was no
// restart (a speaker busy writing its NAND, or the one serving the page restarting into its
// own update), and the time allowed starts again while it gets on. The timers live with the
// update, not with a page.
function waitForCore(wanted: Wanted, attempt: number, took: Took, start: Partial<UpdateRun>) {
  const { speaker, t } = wanted;
  const report = (phase: UpdatePhase, text: string, stage: UpdateStage | null = null) => {
    setRun(speaker, { phase, text, stage });
  };
  setRun(speaker, start);
  took.followed = true;
  let polls = 0;
  let away = 0;
  const tick = async () => {
    const v = await getVersion(speaker);
    if (!isCurrentRun(speaker, attempt)) return;
    if (v !== null && onNewCore(v, away, wanted)) {
      report('updated', `${t('updateDone')} ${v.os}`, 'check');
      return;
    }
    const progress = v?.updateProgress ?? null;
    polls = progress === null ? polls + 1 : 0;
    away = awayAfter(away, v);
    if (progress !== null) setRun(speaker, { stage: 'download', progress });
    else if (!v) setRun(speaker, { stage: 'restart' });
    if (await failedAfter(away, v, speaker, took)) {
      if (isCurrentRun(speaker, attempt)) report('error', t('coreInstallFailed'));
      return;
    }
    if (!isCurrentRun(speaker, attempt)) return;
    if (polls >= UPDATE_MAX_POLLS) {
      report('error', t('updateError'));
      return;
    }
    schedule(speaker, tick, UPDATE_POLL_MS);
  };
  schedule(speaker, tick, FIRST_POLL_MS);
}

// Whether the page follows a speaker whose answer to the update was err, and from which stage.
// Lost on the way (a phone asleep while the speaker restarts), not refused: a speaker that said
// it was installing goes on without the answer, and the page follows it. So it does after a
// gateway's answer, unless the speaker is on the release it ran with no install under way. The
// restart stage also stops the progress reads, whose timer would replace the follow's. A busy
// speaker that says how far its install is has one under way already (asked by this page before
// it lost the answer, or by another phone): the page follows that one from its download.
async function followFrom(
  { speaker, target, from }: Wanted,
  err: unknown,
  took: Took
): Promise<Partial<UpdateRun> | null> {
  if (codeOf(err) === 'busy') {
    const v = await getVersion(speaker);
    if (typeof v?.updateProgress !== 'number') return null;
    return { stage: 'download', progress: v.updateProgress };
  }
  if (!took.update) return null;
  if (!noConnection(err)) {
    if (!gateway(err)) return null;
    const v = await getVersion(speaker);
    if (v && typeof v.updateProgress !== 'number' && !newCore(v.os, target, from)) return null;
  }
  return { stage: 'restart' };
}

export interface CoreUpdate {
  phase: UpdatePhase;
  stage: UpdateStage | null;
  text: string;
  install: () => Promise<void>;
  progress: number | null;
}

// install updates SoundTap (the card asks once first): the speaker downloads the release
// itself, installs it, restarts into it, and this page follows it away and back. target is
// the version on offer ("0.2.0"), from the one it runs ("0.1.0", when known). A report
// without a restart, or a failure, ends in text on the card; the speaker never restarts after
// a failure. While the speaker downloads and writes the release, progress is how far it says
// it is.
export function useCoreUpdate(speaker: string, target: string, from = ''): CoreUpdate {
  const { t } = useI18n();
  const wanted = { speaker, target, from, t };
  const run = useUpdateRun(speaker);
  const report = (next: UpdatePhase, message: string, nextStage: UpdateStage | null = null) => {
    setRun(speaker, { phase: next, text: message, stage: nextStage });
  };

  // Nothing newer than what the speaker runs. A retry of a lost answer gets that too when it
  // reaches the speaker after its restart: the new process does not have the first answer.
  const current = (os = '') => {
    if (newCore(os, target, from)) report('updated', `${t('updateDone')} ${os}`, 'check');
    else report('done', t('upLatest'));
  };

  const follows = async (err: unknown, took: Took, attempt: number): Promise<boolean> => {
    const seen = isCurrentRun(speaker, attempt) ? await followFrom(wanted, err, took) : null;
    if (seen !== null && isCurrentRun(speaker, attempt)) waitForCore(wanted, attempt, took, seen);
    return seen !== null;
  };

  const install = async () => {
    if (['busy', 'updated'].includes(runOf(speaker).phase)) return;
    const attempt = nextRun(speaker);
    setRun(speaker, { progress: null });
    report('busy', '', 'download');
    openUpdateScreen(speaker);
    const took = watchProgress(speaker, attempt);
    took.failures = await getInstallFailures(speaker);
    try {
      const res = await startCoreUpdate(speaker);
      if (!isCurrentRun(speaker, attempt)) return;
      if ('status' in res) {
        current(res.version);
        return;
      }
      if (res.installed === true && res.restarting === true) {
        waitForCore(wanted, attempt, took, { stage: 'restart' });
        return;
      }
      const said = reportReason(res, t) || t('coreInstallFailed');
      report(res.installed === true ? 'done' : 'error', said);
    } catch (err) {
      if (await follows(err, took, attempt)) return;
      const why = await updateFailure(err, speaker, t('coreInstallFailed'), t);
      if (isCurrentRun(speaker, attempt)) report('error', why);
    }
  };

  const { phase, stage, text } = run;
  return { phase, stage, text, install, progress: shownProgress(run) };
}
