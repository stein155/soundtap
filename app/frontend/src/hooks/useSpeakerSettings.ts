// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  useEffect,
  useEffectEvent,
  useRef,
  useState,
  type Dispatch,
  type RefObject,
  type SetStateAction,
} from 'react';
import { saveSettings } from '../lib/api';
import type { DisplayConfig, Preset, Settings, VersionInfo } from '../lib/types';
import { browserZone } from '../lib/zone';
import { fitName } from '../lib/limits';
import { usePageVisible } from './usePageVisible';
import { useSpeakerResource } from './speaker/resource';
import { refreshHeld, refreshResource, type Held } from './speaker/store';
import type { BluetoothStatus } from '../lib/api';

// What Save commits; everything else on the page acts on its own.
export interface SpeakerForm {
  name: string;
  bass: number;
  // Idle minutes before standby: 0 is the default 20, below 0 is never.
  autoOff: number;
  // The loudest anything may set the speaker, 1..100; 0 is none (ADR 0156).
  maxVolume: number;
  // What the AUX input is called; empty is "AUX".
  auxName: string;
  display: DisplayConfig | null;
}

const FIELDS = ['name', 'bass', 'autoOff', 'maxVolume', 'auxName', 'display'] as const;

// How often an open page rereads what the speaker reports.
const REFRESH_MS = 15000;
// How long the page waits for its other reads before it shows without them.
const REST_WAIT_MS = 2500;

const differs = (a: SpeakerForm, b: SpeakerForm, field: keyof SpeakerForm) =>
  JSON.stringify(a[field]) !== JSON.stringify(b[field]);

// The standby clock shows, as on stock, in this browser's zone. A panel that has no zone
// yet gets it once, without waiting for a Save.
const giveClockAZone = (d: DisplayConfig | null, speaker: string) => {
  const zone = browserZone();
  if (d && !d.timezone && !d.clockOff && zone)
    void saveSettings({ display: { ...d, timezone: zone } }, speaker).catch(() => {
      // Best effort: the panel asks again on the next open.
    });
};

const formFrom = (s: Settings, fallbackName: string): SpeakerForm => ({
  name: s.name || fallbackName,
  bass: s.bass?.actual ?? 0,
  autoOff: s.autoOff,
  maxVolume: s.maxVolume ?? 0, // absent from older firmware
  auxName: s.auxName,
  display: s.hasDisplay ? s.display : null,
});

// What this page's own reads of the settings found: the page waits for one rather than
// open on what another page read earlier, and says the speaker is away when it has not
// answered since the page opened.
interface Reached {
  speaker: string;
  state: 'loading' | 'away' | 'answered';
}

// The page's reads, all into the page's one copy of the speaker (speaker/store.ts): the home
// page and the Bluetooth section see what this page reads, and the other way round.
function useReads(speaker: string) {
  const stored = useSpeakerResource('settings', speaker);
  const presets = useSpeakerResource('presets', speaker);
  const bluetooth = useSpeakerResource('bluetooth', speaker);
  const version = useSpeakerResource('version', speaker);
  const [reached, setReached] = useState<Reached>({ speaker, state: 'loading' });
  useEffect(() => {
    let live = true;
    const answered = (ok: boolean) => {
      if (!live) return;
      setReached((r) =>
        ok || r.speaker !== speaker || r.state === 'loading'
          ? { speaker, state: ok ? 'answered' : 'away' }
          : r
      );
    };
    // The page shows once the rest has come too (the Bluetooth row, the version, the
    // presets, a crash to report), so nothing pops in; a slow one is waited for only so long.
    let timer: ReturnType<typeof setTimeout> | undefined;
    const rest = Promise.race([
      Promise.allSettled([
        refreshResource('presets', speaker),
        refreshResource('bluetooth', speaker),
        refreshResource('version', speaker),
        refreshResource('crash', speaker),
      ]),
      new Promise((resolve) => {
        timer = setTimeout(resolve, REST_WAIT_MS);
      }),
    ]);
    void Promise.all([refreshResource('settings', speaker), rest]).then(([ok]) => {
      answered(ok);
    });
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [speaker]);
  // Signal and address change while a page sits open, so it reads them again; a hidden page
  // does not. The form stays as the owner left it.
  const visible = usePageVisible();
  useEffect(() => {
    if (!visible) return undefined;
    let live = true;
    const id = window.setInterval(() => {
      void refreshResource('settings', speaker).then(
        (ok) => live && ok && setReached({ speaker, state: 'answered' })
      );
    }, REFRESH_MS);
    return () => {
      live = false;
      window.clearInterval(id);
    };
  }, [speaker, visible]);
  // Asks a speaker that was away again, now rather than at the next round.
  const retry = async () => {
    if (!(await refreshResource('settings', speaker))) return;
    setReached((r) => (r.speaker === speaker ? { speaker, state: 'answered' } : r));
    for (const kind of ['presets', 'bluetooth', 'version', 'crash'] as const)
      void refreshResource(kind, speaker);
  };
  const state = reached.speaker === speaker ? reached.state : 'loading';
  // undefined while loading; null when the speaker did not answer.
  const settings = settingsAs(state, stored);
  return {
    settings,
    presets: presets ?? [],
    bluetooth: bluetooth ?? null,
    version: version ?? null,
    retry,
  };
}

// What the page holds of the settings: undefined while loading, null when the speaker did
// not answer, else what it said.
function settingsAs(state: Reached['state'], stored: Held<'settings'>): Held<'settings'> {
  if (state === 'loading') return undefined;
  return state === 'away' ? null : stored;
}

// The queue goes on past an earlier save's refusal.
const afterEarlier = () => {
  // That refusal was already reported to the save that made it.
};

// `form` with `fields` as `from` has them.
const withFields = (
  form: SpeakerForm,
  from: SpeakerForm,
  fields: readonly (keyof SpeakerForm)[]
): SpeakerForm => fields.reduce((out, field) => ({ ...out, [field]: from[field] }), form);

// What a save sends: the fields that differ from what the speaker accepted last. known is what
// the page knew of the speaker when Save was pressed: a field the form left as it was there,
// and that moved since, was changed by another phone and is not sent back. A blank name is
// not sent; a name longer than the speaker takes is cut to what it takes (fitName).
function patchOf(sent: SpeakerForm, base: SpeakerForm, known: readonly SpeakerForm[]) {
  const patch: Partial<Record<(typeof FIELDS)[number], unknown>> = {};
  const movedElsewhere = (field: keyof SpeakerForm) =>
    known.length > 0 && known.every((k) => !differs(sent, k, field));
  for (const field of FIELDS)
    if (differs(sent, base, field) && !movedElsewhere(field) && sent[field] !== null)
      patch[field] = field === 'name' ? fitName(sent.name.trim()) : sent[field];
  if (patch.name === '') delete patch.name;
  // The standby clock keeps this browser's time.
  if (sent.display && patch.display !== undefined)
    patch.display = { ...sent.display, timezone: browserZone() ?? '' };
  return patch;
}

// What a save leaves as saved: what was sent, over what the page counted as saved by the time
// the speaker answered, since a read that landed meanwhile may have brought a change made
// elsewhere to another field. A blank name was not sent, so the old one stays.
function acceptedForm(current: SpeakerForm, sent: SpeakerForm, patch: object): SpeakerForm {
  const accepted = withFields(
    current,
    sent,
    FIELDS.filter((field) => field in patch)
  );
  return 'name' in patch ? { ...accepted, name: fitName(sent.name.trim()) } : accepted;
}

type Baseline = RefObject<{ speaker: string; form: SpeakerForm } | null>;

// Every later read of the settings: what the speaker says now, changed from another phone, on
// the speaker itself or over MQTT, becomes what the page counts as saved, and shows wherever
// the form was not changed here. A switch flipped here then goes against it, and an edit not
// saved yet stays as it was typed.
function useFollow(
  speaker: string,
  settings: Held<'settings'>,
  baselineRef: Baseline,
  {
    fallbackRef,
    setSaved,
    setForm,
  }: {
    fallbackRef: RefObject<string>;
    setSaved: (form: SpeakerForm) => void;
    setForm: Dispatch<SetStateAction<SpeakerForm | null>>;
  }
) {
  const follow = useEffectEvent((s: Settings) => {
    const base = baselineRef.current;
    if (base?.speaker !== speaker) return;
    const now = formFrom(s, fallbackRef.current);
    const moved = FIELDS.filter((field) => differs(now, base.form, field));
    if (moved.length === 0) return;
    const next = withFields(base.form, now, moved);
    baselineRef.current = { speaker, form: next };
    setSaved(next);
    setForm(
      (f) =>
        f &&
        withFields(
          f,
          now,
          moved.filter((field) => !differs(f, base.form, field))
        )
    );
  });
  useEffect(() => {
    if (settings) follow(settings);
  }, [settings]);
}

export interface SpeakerSettings {
  settings: Held<'settings'>;
  presets: (Preset | null)[];
  bluetooth: BluetoothStatus | null;
  version: VersionInfo | null;
  form: SpeakerForm | null;
  // What the speaker accepted last: what a row says while an edit on its page is unsaved.
  saved: SpeakerForm | null;
  set: <K extends keyof SpeakerForm>(field: K, value: SpeakerForm[K]) => void;
  commit: <K extends keyof SpeakerForm>(field: K, value: SpeakerForm[K]) => Promise<boolean>;
  dirty: boolean;
  save: () => Promise<boolean>;
  // Reads a speaker that did not answer again.
  retry: () => Promise<void>;
}

// One speaker's settings page: what it reports, and a local form for the fields Save
// commits. Only changed fields are sent, so saving a new name never re-sends a display
// setting the speaker would validate again.
export function useSpeakerSettings(speaker: string, fallbackName: string): SpeakerSettings {
  const { settings, presets, bluetooth, version, retry } = useReads(speaker);
  const [saved, setSaved] = useState<SpeakerForm | null>(null);
  const [form, setForm] = useState<SpeakerForm | null>(null);
  // Only a fallback for a speaker that reports no name. Discovery refreshes it every few
  // seconds, and reloading on that would throw away unsaved edits.
  const fallback = useRef(fallbackName);
  const baseline = useRef<{ speaker: string; form: SpeakerForm } | null>(null);
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  // What the last Save still waiting sends: what a newer Save expects the speaker to have.
  const ahead = useRef<SpeakerForm | null>(null);
  useEffect(() => {
    fallback.current = fallbackName;
  });

  // Once per speaker, from whichever read answers first: a refresh can be the first,
  // and running this again would throw away unsaved edits.
  const startForm = useEffectEvent((s: Settings) => {
    if (baseline.current?.speaker === speaker) return;
    const loaded = formFrom(s, fallback.current);
    baseline.current = { speaker, form: loaded };
    giveClockAZone(loaded.display, speaker);
    setSaved(loaded);
    setForm(loaded);
  });

  useEffect(() => {
    if (settings) startForm(settings);
  }, [settings]);
  useFollow(speaker, settings, baseline, { fallbackRef: fallback, setSaved, setForm });

  const changed = (field: keyof SpeakerForm) => !!form && !!saved && differs(form, saved, field);

  const send = async (sent: SpeakerForm, known: readonly SpeakerForm[] = []) => {
    const base = baseline.current;
    if (base?.speaker !== speaker) return false; // the room changed while this waited
    const patch = patchOf(sent, base.form, known);
    if (Object.keys(patch).length > 0) {
      await saveSettings(patch, speaker);
      refreshHeld('settings', speaker); // the home page's copy and this page's own
    }
    const accepted = acceptedForm(baseline.current?.form ?? base.form, sent, patch);
    baseline.current = { speaker, form: accepted };
    setSaved(accepted);
    setForm((f) => (f === sent ? accepted : f));
    return 'name' in patch;
  };

  const enqueue = async <T>(job: () => Promise<T>) => {
    const turn = queue.current.catch(afterEarlier).then(job);
    queue.current = turn;
    return turn;
  };

  // Two SaveBars have their own busy state, so saves can be asked for side by side. They go
  // out one at a time, each against what the speaker accepted last: requests that overlap
  // can land in either order, and no answer says which value stuck.
  // Rejects with the speaker's reason when it refuses; returns whether the name changed.
  const save = async () => {
    if (!form) return false;
    const sent = form;
    const known = [baseline.current?.form ?? sent, ahead.current ?? sent];
    ahead.current = sent;
    return enqueue(async () => send(sent, known)).finally(() => {
      if (ahead.current === sent) ahead.current = null;
    });
  };

  const set = <K extends keyof SpeakerForm>(field: K, value: SpeakerForm[K]) =>
    setForm((f) => (f ? { ...f, [field]: value } : f));

  // A switch, a slider or a choice goes to the speaker at once: this field alone, against
  // what the speaker accepted last, so an unsaved name typed elsewhere is not sent with it.
  // In the same queue as save. Rejects with the speaker's reason when it refuses.
  const commit = async <K extends keyof SpeakerForm>(field: K, value: SpeakerForm[K]) => {
    set(field, value);
    return enqueue(async () => {
      const base = baseline.current;
      if (base?.speaker !== speaker) return false;
      return send({ ...base.form, [field]: value }).catch((e: unknown) => {
        // Refused: the control goes back to what the speaker still has.
        const kept = baseline.current?.form[field];
        if (kept !== undefined) set(field, kept);
        throw e;
      });
    });
  };

  return {
    settings,
    presets,
    bluetooth,
    version,
    form,
    saved,
    set,
    commit,
    dirty: FIELDS.some(changed),
    save,
    retry,
  };
}
