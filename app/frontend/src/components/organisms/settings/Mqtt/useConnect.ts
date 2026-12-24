// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState } from 'react';
import { getMqttStatus } from '../../../../lib/api';
import { speakerArg } from '../../../../hooks/useRooms';
import type { HouseholdMqtt, MqttForm } from '../../../../hooks/useHouseholdMqtt';

// How often the link is asked for after a save, and how long before the set-up stops
// waiting. The speaker reconnects at once on a save (mqttbridge Reload), but a broker that
// does not answer takes as long as the connection's own timeout to fail.
const POLL_MS = 1000;
const WAIT_MS = 20_000;

// Where the last step stands: connecting, connected, or not, with the speaker's reason
// ('' when it gave none in time, and 'unsaved' when the settings were not taken at all).
export type ConnectPhase =
  { kind: 'busy' } | { kind: 'done' } | { kind: 'failed'; error: string } | { kind: 'unsaved' };

type Link = Awaited<ReturnType<typeof getMqttStatus>>;

const wait = async (ms: number) =>
  new Promise<void>((done) => {
    setTimeout(done, ms);
  });

// Asks for the link until it is up or reports an error it did not have before the save:
// the speaker keeps its last error until the next attempt ends, so an error that was
// already there says nothing about the new settings. At the deadline the last answer counts.
async function waitForLink(
  speaker: string | undefined,
  before: string,
  deadline: number,
  live: () => boolean
): Promise<ConnectPhase | null> {
  await wait(POLL_MS);
  if (!live()) return null;
  const link: Link = await getMqttStatus(speaker);
  if (link?.connected === true) return { kind: 'done' };
  const error = link?.lastError ?? '';
  if (error && error !== before) return { kind: 'failed', error };
  if (Date.now() >= deadline) return { kind: 'failed', error };
  return waitForLink(speaker, before, deadline, live);
}

// The set-up's last step: save the settings with MQTT on, then wait for what a speaker reports
// about its link to the broker. Every online speaker gets the settings; the first that answers
// speaks for them.
export function useConnect(mqtt: HouseholdMqtt): {
  phase: ConnectPhase;
  connect: (next: MqttForm) => Promise<void>;
} {
  const [phase, setPhase] = useState<ConnectPhase>({ kind: 'busy' });
  // Each attempt's number: a newer attempt, or leaving the page, makes an older one's
  // answers moot.
  const attempt = useRef(0);
  useEffect(
    () => () => {
      attempt.current += 1;
    },
    []
  );
  const connect = async (next: MqttForm) => {
    attempt.current += 1;
    const mine = attempt.current;
    const live = () => mine === attempt.current;
    setPhase({ kind: 'busy' });
    const asked = await Promise.all(
      mqtt.online.map(async (r) => {
        const speaker = speakerArg(r);
        return { speaker, link: await getMqttStatus(speaker) };
      })
    );
    const source = asked.find((a) => a.link !== null) ?? asked.at(0);
    try {
      await mqtt.save({ ...next, enabled: true });
    } catch {
      if (live()) setPhase({ kind: 'unsaved' });
      return;
    }
    const outcome = await waitForLink(
      source?.speaker,
      source?.link?.lastError ?? '',
      Date.now() + WAIT_MS,
      live
    );
    if (outcome && live()) setPhase(outcome);
  };
  return { phase, connect };
}
