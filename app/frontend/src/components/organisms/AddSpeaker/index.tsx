// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import { Animated, Platform, Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { Spinner } from '../../atoms/Spinner';
import { ProgressRing } from '../../molecules/ProgressRing';
import { Frame } from '../../molecules/SaveBar';
import { ListLoading } from '../../molecules/SheetLoading';
import { SheetEmpty } from '../../molecules/SheetEmpty';
import { useI18n, type TranslateFn } from '../../../lib/i18n';
import type { Room } from '../../../hooks/useRooms';
import { useEscape } from '../../../hooks/useEscape';
import { usePush } from '../../../ui/motion';
import { Consent, Installed } from '../../../native/install/parts';
import type { InstallT } from '../../../native/install/messages';
import { noteOf, useUntestedConfirm } from '../../../native/install/Untested';
import { AppInstall } from './appInstall';
import type { AppTarget } from './appTarget';
import { a } from './look';
import { Confirm, Failed, FoundList, Head, SetupSteps, Start, named } from './parts';
import { useAddSpeaker, type Found, type Step } from './useAddSpeaker';

// The app installs through setup mode itself; a web page installs only over the Wi-Fi.
const appInstalls = Platform.OS !== 'web';

interface Ctx {
  t: TranslateFn;
  it: InstallT;
  rooms: Room[];
  agreed: boolean;
  setAgreed: (v: boolean) => void;
  setApp: (target: AppTarget) => void;
  onOpen: (p: Found) => void;
  find: () => void;
  start: (p: Found, recheck?: boolean) => void;
  // The install the owner agreed to; one more question first on an untested model.
  ask: () => void;
  confirm: (p: Found) => void;
  setup: () => void;
}

interface Shown {
  body: ReactNode;
  actions?: ReactNode;
}

type Views = { [K in Step['kind']]: (step: Extract<Step, { kind: K }>, c: Ctx) => Shown };

// A speaker that is not listed: the app's way through setup mode. A web page says nothing of
// setup mode: it reaches only what is on the Wi-Fi.
const notListed = (c: Ctx) =>
  appInstalls ? (
    <Button variant="ghost" onPress={c.setup}>
      {c.t('addNotListed')}
    </Button>
  ) : undefined;

// The bar already names the page.
const intro = (c: Ctx) => <Text style={a.intro}>{c.t('addIntro')}</Text>;

const views: Views = {
  // The search starts only at the owner's press.
  start: (_, c) => ({
    body: <Start title={c.t('addStartTitle')} text={c.t('addStartText')} />,
    actions: <Button onPress={c.find}>{c.t('addScan')}</Button>,
  }),
  search: (_, c) => ({
    body: (
      <>
        {intro(c)}
        <View role="status" style={a.waiting}>
          <Spinner small />
          <Text style={a.waitingText}>{c.t('addSearching')}</Text>
        </View>
        <ListLoading rows={3} bleed={false} />
      </>
    ),
    actions: notListed(c),
  }),
  list: (step, c) => ({
    body: (
      <>
        {intro(c)}
        <FoundList
          found={step.found}
          rooms={c.rooms}
          it={c.it}
          onInstall={(p) => {
            c.setAgreed(false);
            c.confirm(p);
          }}
        />
      </>
    ),
    actions: notListed(c),
  }),
  none: (_, c) => ({
    body: (
      <SheetEmpty page model="SoundTouch 20" title={c.t('addNoneTitle')}>
        {c.t(appInstalls ? 'addNoneText' : 'addNoneWeb')}
      </SheetEmpty>
    ),
    actions: (
      <>
        <Button variant="stockholm" onPress={c.find}>
          {c.t('addSearchAgain')}
        </Button>
        {notListed(c)}
      </>
    ),
  }),
  confirm: (step, c) => ({
    body: <Confirm speaker={step.speaker} t={c.it} />,
    // With the button, so what it waits for is always in sight.
    actions: (
      <>
        <View style={a.consent}>
          <Consent checked={c.agreed} label={c.it('confirmCheck')} onChange={c.setAgreed} />
        </View>
        <Button disabled={!c.agreed} onPress={c.ask}>
          {c.it('start')}
        </Button>
      </>
    ),
  }),
  run: (step, c) => ({
    body: (
      <View style={a.run}>
        <ProgressRing
          model={step.speaker.type}
          percent={step.percent}
          eyebrow={named(step.speaker)}
          status={c.it(step.status)}
          label={c.it('title')}
        >
          {c.it('runText')}
        </ProgressRing>
      </View>
    ),
  }),
  done: ({ speaker }, c) => ({
    body: (
      <Head
        art={<Installed model={speaker.type} />}
        eyebrow={speaker.name}
        title={c.it('doneTitle')}
        text={c.it(speaker.untested === true ? 'untestedDone' : 'doneText')}
      />
    ),
    actions: (
      <>
        <Button onPress={() => c.onOpen(speaker)}>{c.t('addOpen', { name: speaker.name })}</Button>
        <Button variant="ghost" onPress={c.find}>
          {c.t('addAnother')}
        </Button>
      </>
    ),
  }),
  stalled: ({ speaker }, c) => ({
    body: <Head eyebrow={speaker.name} title={c.it('stalled')} text={c.it('checkHelp')} />,
    actions: <Button onPress={() => c.start(speaker, true)}>{c.it('checkStatus')}</Button>,
  }),
  offline: ({ speaker }, c) => ({
    body: <Head eyebrow={speaker.name} title={c.t('offlineTitle')} text={c.it('checkHelp')} />,
    actions: (
      <>
        <Button onPress={() => c.start(speaker, true)}>{c.it('checkStatus')}</Button>
        <Button variant="ghost" onPress={c.find}>
          {c.t('addPickOther')}
        </Button>
      </>
    ),
  }),
  failed: ({ speaker, clock, why }, c) => ({
    body: (
      <Failed
        speaker={speaker}
        clock={clock}
        why={why}
        it={c.it}
        onApp={appInstalls ? () => c.setApp({ ip: speaker.ip, speaker }) : undefined}
      />
    ),
    actions: (
      <>
        <Button onPress={() => c.start(speaker)}>{c.it('retry')}</Button>
        <Button variant="ghost" onPress={c.find}>
          {c.t('addPickOther')}
        </Button>
      </>
    ),
  }),
  // Only in the app: a web page has no way here.
  setup: (_, c) => ({
    body: (
      <>
        <SetupSteps t={c.it} />
        <Text style={a.note}>{c.t('addSetupBoseApp')}</Text>
      </>
    ),
    actions: (
      <Button variant="ghost" onPress={() => c.setApp('unseen')}>
        {c.t('addSetupBoseGo')}
      </Button>
    ),
  }),
};

function show(step: Step, c: Ctx): Shown {
  let shown: Shown;
  switch (step.kind) {
    case 'start':
      shown = views.start(step, c);
      break;
    case 'search':
      shown = views.search(step, c);
      break;
    case 'list':
      shown = views.list(step, c);
      break;
    case 'none':
      shown = views.none(step, c);
      break;
    case 'confirm':
      shown = views.confirm(step, c);
      break;
    case 'run':
      shown = views.run(step, c);
      break;
    case 'done':
      shown = views.done(step, c);
      break;
    case 'stalled':
      shown = views.stalled(step, c);
      break;
    case 'offline':
      shown = views.offline(step, c);
      break;
    case 'failed':
      shown = views.failed(step, c);
      break;
    case 'setup':
      shown = views.setup(step, c);
      break;
  }
  return shown;
}

// A speaker that joins the Wi-Fi from setup mode shows up among the rooms: search again.
function useJoined(rooms: Room[], waiting: boolean, find: () => void): void {
  const known = useRef(new Set(rooms.map((r) => r.id)));
  useEffect(() => {
    if (!waiting) {
      known.current = new Set(rooms.map((r) => r.id));
      return;
    }
    if (rooms.some((r) => !known.current.has(r.id))) find();
  }, [rooms, waiting, find]);
}

// The steps one deeper than the list: Back leads to it instead of off the page.
const DEEPER: ReadonlySet<Step['kind']> = new Set(['confirm', 'failed', 'offline', 'setup']);

// Speaker toevoegen (the side menu): puts SoundTap on another SoundTouch. After a press on
// Scan the speaker behind the page searches its Wi-Fi for ones with Bose's software and
// installs SoundTap on one over the network; the page never says which speaker that is; in the app, one that is not on the Wi-Fi goes through setup mode.
export function AddSpeaker({
  rooms,
  onOpen,
  onDeeper,
}: {
  readonly rooms: Room[];
  // Goes to a speaker once SoundTap runs on it.
  readonly onOpen: (p: Found) => void;
  // Tells the page's bar where its Back leads on a deeper step, and null off one.
  readonly onDeeper?: ((back: (() => void) | null) => void) | undefined;
}): ReactElement {
  const { t } = useI18n();
  const { step, t: it, find, start, confirm, setup } = useAddSpeaker();
  const [agreed, setAgreed] = useState(false);
  const [app, setApp] = useState<AppTarget | null>(null);
  useJoined(rooms, step.kind === 'setup', find);
  const deeper = DEEPER.has(step.kind);
  useEscape(deeper, find);
  useEffect(() => onDeeper?.(deeper ? find : null), [deeper, find, onDeeper]);
  const chosen = step.kind === 'confirm' ? step.speaker : null;
  const untested = useUntestedConfirm(chosen && noteOf(chosen), it, () => {
    if (chosen) start(chosen);
  });
  const ctx: Ctx = {
    t,
    it,
    rooms,
    agreed,
    setAgreed,
    setApp,
    onOpen,
    find,
    start,
    ask: untested.ask,
    confirm,
    setup,
  };
  const { body, actions } = show(step, ctx);
  const pushIn = usePush(step.kind);
  return (
    <>
      <Animated.View style={[a.page, pushIn]}>{body}</Animated.View>
      {actions !== undefined && <Frame gap={8}>{actions}</Frame>}
      {untested.sheet}
      {app !== null && (
        <AppInstall
          target={app}
          onClose={() => {
            setApp(null);
            find();
          }}
        />
      )}
    </>
  );
}
