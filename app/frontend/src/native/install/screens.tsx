// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Spinner } from '../../components/atoms/Spinner';
import { modelKey } from '../../components/molecules/ModelArt/model';
import { ProgressRing } from '../../components/molecules/ProgressRing';
import { o } from '../../components/organisms/OfflinePage/look';
import type { StockSpeaker } from '../../lib/install/stock';
import { color, inheritFont, leading } from '../../ui/tokens';
import type { Phase } from './flow';
import type { InstallT } from './messages';
import { Installed, SetupMode } from './parts';
import { progress, setupNetwork } from './phase';

// The install wizard's screens, as the design's "Installeren" draws them.

const s = StyleSheet.create({
  run: {
    flexGrow: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 32,
    paddingVertical: 24,
  },
  done: { alignItems: 'center', paddingTop: 28, paddingHorizontal: 24, paddingBottom: 28 },
  steps: {
    paddingTop: 12,
    paddingBottom: 8,
    paddingHorizontal: 16,
    backgroundColor: color.surface,
  },
  step: { flexDirection: 'row', gap: 6, paddingVertical: 6 },
  stepNo: {
    ...inheritFont,
    minWidth: 14,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink,
  },
  stepText: {
    ...inheritFont,
    flexShrink: 1,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink,
  },
  waiting: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 12,
    paddingHorizontal: 16,
    borderTopWidth: 1,
    borderTopColor: color.border,
    backgroundColor: color.surface,
  },
  waitingText: { ...inheritFont, flexShrink: 1, fontSize: 13, color: color.ink3 },
});

export function Heading({
  eyebrow,
  title,
  text,
}: {
  readonly eyebrow: string;
  readonly title: string;
  readonly text: string;
}): ReactElement {
  return (
    <View style={[o.head, { alignItems: 'flex-start' }]}>
      <Text style={[o.name, { textAlign: 'left' }]}>{eyebrow}</Text>
      <Text role="heading" aria-level={1} style={[o.title, { textAlign: 'left' }]}>
        {title}
      </Text>
      <Text style={[o.text, { textAlign: 'left', maxWidth: undefined }]}>{text}</Text>
    </View>
  );
}

// The speaker's name and model, as Bose's software gave them, for the eyebrow.
export function named(speaker: StockSpeaker | null, t: InstallT): string {
  if (!speaker) return t('thisSpeaker');
  return speaker.type ? `${speaker.name} · ${speaker.type}` : speaker.name;
}

function Running({
  phase,
  speaker,
  t,
}: {
  readonly phase: Phase;
  readonly speaker: StockSpeaker | null;
  readonly t: InstallT;
}): ReactElement {
  const { percent, status } = progress(phase);
  return (
    <View style={s.run}>
      <ProgressRing
        model={speaker?.type}
        percent={percent}
        eyebrow={named(speaker, t)}
        status={t(status)}
        label={t('title')}
      >
        {t('runText')}
      </ProgressRing>
    </View>
  );
}

// The end (design: "Klaar"): the speaker ticked on its disc, its name, and that it is back
// in a minute.
function Done({
  speaker,
  t,
}: {
  readonly speaker: StockSpeaker | null;
  readonly t: InstallT;
}): ReactElement {
  return (
    <View style={[s.done, { backgroundColor: color.surface }]}>
      <Installed model={speaker?.type} />
      <Text style={o.name}>{speaker?.name ?? t('thisSpeaker')}</Text>
      <Text role="heading" aria-level={1} style={o.title}>
        {t('doneTitle')}
      </Text>
      <Text style={o.text}>{t(speaker?.untested === true ? 'untestedDone' : 'doneText')}</Text>
    </View>
  );
}

// What to do, a numbered line each, and what the wizard waits for meanwhile.
function Steps({
  lines,
  waiting,
}: {
  readonly lines: readonly string[];
  readonly waiting: string;
}): ReactElement {
  return (
    <>
      <View role="list" style={s.steps}>
        {lines.map((line, i) => (
          <View key={line} role="listitem" style={s.step}>
            <Text style={s.stepNo}>{`${i + 1}.`}</Text>
            <Text style={s.stepText}>{line}</Text>
          </View>
        ))}
      </View>
      <View role="status" style={s.waiting}>
        <Spinner small />
        <Text style={s.waitingText}>{waiting}</Text>
      </View>
    </>
  );
}

// The speaker in setup mode: on its own network now, which the phone has to join.
function Join({
  speaker,
  t,
}: {
  readonly speaker: StockSpeaker | null;
  readonly t: InstallT;
}): ReactElement {
  const name = speaker?.name ?? t('thisSpeaker');
  const network = setupNetwork(speaker);
  return (
    <>
      <Heading eyebrow={t('joinEyebrow', { name })} title={t('joinTitle')} text={t('joinText')} />
      <Steps
        lines={[t('join1'), network ? t('joinNetwork', { network }) : t('join2'), t('join3')]}
        waiting={t('joinWaiting')}
      />
    </>
  );
}

// The way to setup mode: the keys to hold, and what the speaker then shows.
function ToSetupMode({
  speaker,
  unseen,
  t,
}: {
  readonly speaker: StockSpeaker | null;
  readonly unseen: boolean;
  readonly t: InstallT;
}): ReactElement {
  const name = speaker?.name ?? t('thisSpeaker');
  const display = modelKey(speaker?.type) === 'st20';
  return (
    <>
      <Heading
        eyebrow={unseen ? t('apNewEyebrow') : t('apEyebrow', { name })}
        title={t('apTitle')}
        text={t(unseen ? 'apNewText' : 'apText')}
      />
      <SetupMode
        model={speaker?.type}
        labels={{
          preset: t('apKeyPreset'),
          volume: t('apKeyVolume'),
          light: t('apSeeLight'),
          display: t('apSeeDisplay'),
        }}
      />
      <Steps
        lines={[t('apHoldFor'), t(display ? 'apDisplay' : 'apLight'), t('apJoin')]}
        waiting={t('apWaiting')}
      />
    </>
  );
}

export function PhaseView({
  phase,
  speaker,
  unseen,
  t,
}: {
  readonly phase: Phase;
  readonly speaker: StockSpeaker | null;
  readonly unseen: boolean;
  readonly t: InstallT;
}): ReactElement {
  switch (phase.kind) {
    case 'join':
      return <Join speaker={speaker} t={t} />;
    case 'ap':
      return <ToSetupMode speaker={speaker} unseen={unseen} t={t} />;
    case 'done':
      return <Done speaker={speaker} t={t} />;
    case 'failed':
      return <Heading eyebrow={named(speaker, t)} title={t('failedTitle')} text={phase.why} />;
    case 'reach':
    case 'http':
    case 'fetch':
    case 'send':
    case 'restart':
    default:
      return <Running phase={phase} speaker={speaker} t={t} />;
  }
}
