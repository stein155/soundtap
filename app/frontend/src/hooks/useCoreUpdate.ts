// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getVersion, startCoreUpdate } from '../lib/api';
import { getInstallFailures } from '../lib/api/health';
import { noConnection } from '../lib/base';
import { reportReason, statusOf } from '../lib/failure';
import { updateFailure } from './trials';
import { useI18n } from '../lib/i18n';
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
// (it has the update in hand), and how many failed installs it counted before the update,
// null when it does not say.
interface Took {
  update: boolean;
  failures: number | null;
}

// How far the speaker says it is while the request stays open (it downloads and writes the
// release meanwhile): GET /api/version's updateProgress, null when it does not say.
function watchProgress(speaker: string, attempt: number): Took {
  const took: Took = { update: false, failures: null };
  const watching = () => {
    const now = runOf(speaker);
    return isCurrentRun(speaker, attempt) && now.phase === 'busy' && now.stage === 'download';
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
  const run = useUpdateRun(speaker);
  const report = (next: UpdatePhase, message: string, nextStage: UpdateStage | null = null) => {
    setRun(speaker, { phase: next, text: message, stage: nextStage });
  };

  // Done once the speaker answers on the new Core: the one on offer, or a newer one, since
  // the speaker installs the newest release it finds when asked, which may have come out
  // after the card was drawn. One that came back from its restart on the version it ran fell
  // back to it, and one that never left and counts one more failed install than before failed
  // there. The timers live with the update, not with this page.
  const waitForCore = (attempt: number, took: Took) => {
    let polls = 0;
    let away = false;
    const tick = async () => {
      polls += 1;
      const v = await getVersion(speaker);
      if (!isCurrentRun(speaker, attempt)) return;
      if (v && (v.os === target || (away && newCore(v.os, target, from)))) {
        report('updated', `${t('updateDone')} ${v.os}`, 'check');
        return;
      }
      if (!v) {
        away = true;
        setRun(speaker, { stage: 'restart' });
      } else if (away || (await failedSince(speaker, took, v))) {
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
  };

  // Nothing newer than what the speaker runs. A retry of a lost answer gets that too when it
  // reaches the speaker after its restart: the new process does not have the first answer.
  const current = (os = '') => {
    if (newCore(os, target, from)) report('updated', `${t('updateDone')} ${os}`, 'check');
    else report('done', t('upLatest'));
  };

  // Lost on the way (a phone asleep while the speaker restarts), not refused: a speaker that said
  // it was installing goes on without the answer, and the page follows it. So it does after a
  // gateway's answer, unless the speaker is on the release it ran with no install under way. The
  // restart stage also stops the progress reads, whose timer would replace this one's.
  const follows = async (err: unknown, took: Took, attempt: number): Promise<boolean> => {
    if (!took.update || !isCurrentRun(speaker, attempt)) return false;
    if (!noConnection(err)) {
      if (!gateway(err)) return false;
      const v = await getVersion(speaker);
      if (v && typeof v.updateProgress !== 'number' && !newCore(v.os, target, from)) return false;
    }
    if (!isCurrentRun(speaker, attempt)) return true;
    setRun(speaker, { stage: 'restart' });
    waitForCore(attempt, took);
    return true;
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
        setRun(speaker, { stage: 'restart' });
        waitForCore(attempt, took);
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
