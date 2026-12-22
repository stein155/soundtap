// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Linking, StyleSheet, Text, View } from 'react-native';
import { Spinner } from '../../components/atoms/Spinner';
import { ModelArt } from '../../components/molecules/ModelArt';
import { useDrawingDisc } from '../../components/molecules/ModelArt/disc';
import { modelKey } from '../../components/molecules/ModelArt/model';
import { ProgressRing } from '../../components/molecules/ProgressRing';
import { o } from '../../components/organisms/OfflinePage/look';
import type { StockSpeaker } from '../../lib/install/stock';
import { color, inheritFont, leading, weight } from '../../ui/tokens';
import type { Phase } from './flow';
import type { InstallT } from './messages';
import { Consent, Installed, SetupMode } from './parts';
import { progress, setupNetwork } from './phase';

// The install wizard's screens, as the design's "Installeren" draws them.

// Where going back to Bose is told (docs/owners/install.md, on the documentation site).
const BACK_TO_BOSE = 'https://stein155.github.io/soundtap/owners/install/#going-back-to-bose';

const s = StyleSheet.create({
  run: {
    flexGrow: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 32,
    paddingVertical: 24,
  },
  section: {
    ...inheritFont,
    ...weight(700),
    paddingVertical: 13,
    paddingHorizontal: 16,
    fontSize: 13,
    letterSpacing: 0.5,
    color: color.ink2,
    backgroundColor: color.surface3,
  },
  list: { paddingVertical: 4, paddingHorizontal: 16, backgroundColor: color.surface },
  item: {
    ...inheritFont,
    paddingVertical: 8,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink2,
  },
  link: { ...weight(600), color: color.ink, textDecorationLine: 'underline' },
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
function named(speaker: StockSpeaker | null, t: InstallT): string {
  if (!speaker) return t('thisSpeaker');
  return speaker.type ? `${speaker.name} · ${speaker.type}` : speaker.name;
}

export function Confirm({
  speaker,
  t,
  agreed,
  onAgree,
}: {
  readonly speaker: StockSpeaker | null;
  readonly t: InstallT;
  readonly agreed: boolean;
  readonly onAgree: (v: boolean) => void;
}): ReactElement {
  const lift = useDrawingDisc();
  return (
    <>
      <View style={o.head}>
        <View aria-hidden style={[o.disc, lift]}>
          <View style={{ width: '100%', height: '100%' }}>
            <ModelArt model={speaker?.type} />
          </View>
        </View>
        <Text style={o.name}>{named(speaker, t)}</Text>
        <Text role="heading" aria-level={1} style={o.title}>
          {t('confirmTitle')}
        </Text>
        <Text style={o.text}>{t('confirmText')}</Text>
      </View>
      <Text role="heading" aria-level={2} style={s.section}>
        {t('confirmChanges')}
      </Text>
      <View style={s.list}>
        <Text style={s.item}>{`• ${t('confirmOverwrite')}`}</Text>
        <Text style={s.item}>{`• ${t('confirmControl')}`}</Text>
        <Text style={s.item}>
          {`• ${t('confirmBack')} `}
          <Text
            role="link"
            style={s.link}
            onPress={() => {
              void Linking.openURL(BACK_TO_BOSE);
            }}
          >
            {t('confirmBackLink')}
          </Text>
        </Text>
      </View>
      <View style={{ paddingHorizontal: 16, paddingTop: 16 }}>
        <Consent checked={agreed} label={t('confirmCheck')} onChange={onAgree} />
      </View>
    </>
  );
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
      <Text style={o.text}>{t('doneText')}</Text>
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
