// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import { getReleases } from '../lib/api';
import type { Releases, VersionInfo } from '../lib/types';

// What each speaker last said about its releases, by the speaker and the version it ran. The
// settings list, the speaker's page and its Updates page ask one after the other, and each
// page after the first starts from that answer: it showed the version without its New badge,
// or "Not checked yet", until its own answer came. Every page still asks again. An answer
// from before the speaker updated is none for the version it runs now.
const known = new Map<string, Releases>();

const keyOf = (speaker: string, version: VersionInfo | null) =>
  version ? [speaker, version.version, version.os, version.app].join('|') : speaker;

interface Answer {
  key: string;
  releases: Releases | null;
}

// The speaker's release list, asked on every mount and once more for each `check`: what it
// last said meanwhile, undefined while nothing is known, null when it did not answer. Asks
// nothing while not enabled. A switch to another speaker drops what the one before answers.
export function useReleases(
  speaker: string,
  version: VersionInfo | null,
  enabled: boolean,
  check = 0
): Releases | null | undefined {
  const key = keyOf(speaker, version);
  const [answer, setAnswer] = useState<Answer | null>(null);
  useEffect(() => {
    if (!enabled) return undefined;
    let current = true;
    void getReleases(speaker).then((releases) => {
      if (!current) return;
      if (releases) known.set(key, releases);
      setAnswer({ key, releases });
    });
    return () => {
      current = false;
    };
  }, [speaker, key, enabled, check]);
  if (!enabled) return undefined;
  return answer?.key === key ? answer.releases : known.get(key);
}

// For tests: no answer outlives the test that read it.
export function resetReleases(): void {
  known.clear();
}
