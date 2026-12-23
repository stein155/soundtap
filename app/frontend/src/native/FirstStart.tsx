// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Linking, ScrollView, StyleSheet, Text, View } from 'react-native';
import Svg, { Circle, G, Path } from 'react-native-svg';
import { Button } from '../components/atoms/Button';
import { Icon } from '../components/atoms/Icon';
import { o } from '../components/organisms/OfflinePage/look';
import { useI18n } from '../lib/i18n';
import { Tap } from '../ui/Tap';
import { isTV } from '../ui/tv';
import { color, inheritFont, insetTop, leading, weight } from '../ui/tokens';
import { appT } from './appMessages';

// The app's very first start (design: "Eerste start"): what SoundTap is, then why the phone
// is about to ask for the local network, before the system asks. Never again afterwards.
const s = StyleSheet.create({
  page: { flexGrow: 1, flexShrink: 1, flexBasis: 0, backgroundColor: color.surface },
  pageIn: { flexGrow: 1, paddingTop: insetTop },
  body: { flexGrow: 1, paddingTop: 80, paddingHorizontal: 24 },
  title: {
    ...inheritFont,
    ...weight(600),
    marginTop: 28,
    fontSize: 30,
    lineHeight: leading(30, 1.15),
    letterSpacing: 30 * -0.02,
    color: color.ink,
  },
  text: {
    ...inheritFont,
    marginTop: 12,
    fontSize: 15,
    lineHeight: leading(15, 1.55),
    color: color.ink3,
  },
  note: {
    ...inheritFont,
    marginTop: 12,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.ink3,
  },
  points: { marginTop: 20 },
  point: { flexDirection: 'row', gap: 14, paddingVertical: 12 },
  pointIcon: {
    width: 40,
    height: 40,
    borderRadius: 20,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: color.surface2,
  },
  pointText: { flexShrink: 1 },
  pointTitle: { ...inheritFont, ...weight(600), fontSize: 15, color: color.ink },
  pointSub: {
    ...inheritFont,
    marginTop: 2,
    fontSize: 13,
    lineHeight: leading(13, 1.45),
    color: color.ink3,
  },
  disc: {
    alignSelf: 'center',
    width: 148,
    height: 148,
    borderRadius: 999,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: color.surface2,
  },
  dots: { flexDirection: 'row', justifyContent: 'center', gap: 8, paddingBottom: 18 },
  dot: { width: 6, height: 6, borderRadius: 3, backgroundColor: color.borderStrong },
  dotOn: { width: 18, backgroundColor: color.ink },
  // A TV's screen is wide and low (540 dp at 1080p): less air above, the points closer
  // together and a button of a sensible width, so the page and its button fit on it.
  tvBody: { paddingTop: 28, paddingHorizontal: 48 },
  tvPoint: { paddingVertical: 6 },
  tvActions: { alignSelf: 'center', width: 360, paddingBottom: 24 },
});

const DOTS = [
  [152, 76, 1],
  [168, 100, 1],
  [176, 128, 1],
  [172, 48, 0.6],
  [196, 76, 0.6],
  [210, 108, 0.6],
  [214, 142, 0.6],
] as const;

function Logo(): ReactElement {
  return (
    <Svg width={84} height={89} viewBox="60 40 162 172" aria-hidden>
      <Path d="M124 60V176" fill="none" stroke={color.ink} strokeWidth={16} strokeLinecap="round" />
      <Circle cx={96} cy={176} r={28} fill="none" stroke={color.ink} strokeWidth={16} />
      <G fill={color.ink}>
        {DOTS.map(([cx, cy, op]) => (
          <Circle key={`${cx}-${cy}`} cx={cx} cy={cy} r={8} fillOpacity={op} />
        ))}
      </G>
    </Svg>
  );
}

function Steps({ at }: { readonly at: number }): ReactElement {
  return (
    <View aria-hidden style={s.dots}>
      {[0, 1, 2].map((i) => (
        <View key={i} style={[s.dot, i === at && s.dotOn]} />
      ))}
    </View>
  );
}

function Page({
  children,
  at,
  actions,
}: {
  readonly children: ReactNode;
  readonly at?: number;
  readonly actions: ReactNode;
}): ReactElement {
  return (
    <ScrollView style={s.page} contentContainerStyle={s.pageIn}>
      <View style={[s.body, isTV() && s.tvBody]}>{children}</View>
      {at !== undefined && <Steps at={at} />}
      <View style={[o.actions, { marginTop: 0 }, isTV() && s.tvActions]}>{actions}</View>
    </ScrollView>
  );
}

function Point({
  icon,
  title,
  text,
}: {
  readonly icon: ReactElement;
  readonly title: string;
  readonly text: string;
}): ReactElement {
  return (
    <View style={[s.point, isTV() && s.tvPoint]}>
      <View aria-hidden style={s.pointIcon}>
        {icon}
      </View>
      <View style={s.pointText}>
        <Text style={s.pointTitle}>{title}</Text>
        <Text style={s.pointSub}>{text}</Text>
      </View>
    </View>
  );
}

export function Welcome({ onNext }: { readonly onNext: () => void }): ReactElement {
  const { lang } = useI18n();
  const at = appT(lang);
  const icon = { width: 20, height: 20 } as const;
  return (
    <Page
      at={0}
      actions={
        <Tap onPress={onNext} style={o.primary} preferredFocus>
          <Text style={o.primaryText}>{at('next')}</Text>
        </Tap>
      }
    >
      <Logo />
      <Text role="heading" aria-level={1} style={s.title}>
        {at('welcomeTitle')}
      </Text>
      <Text style={s.text}>{at('welcomeText')}</Text>
      <View style={s.points}>
        <Point
          icon={<Icon.note {...icon} />}
          title={at('welcomeMusic')}
          text={at('welcomeMusicText')}
        />
        <Point
          icon={<Icon.home {...icon} />}
          title={at('welcomeHome')}
          text={at('welcomeHomeText')}
        />
        <Point
          icon={<Icon.speaker {...icon} />}
          title={at('welcomeEach')}
          text={at('welcomeEachText')}
        />
      </View>
    </Page>
  );
}

export function Permission({
  waiting,
  onNext,
}: {
  // The system asks, or the first speaker is on its way.
  readonly waiting: boolean;
  readonly onNext: () => void;
}): ReactElement {
  const { lang } = useI18n();
  const at = appT(lang);
  return (
    <Page
      at={1}
      actions={
        <Tap onPress={onNext} disabled={waiting} busy={waiting} style={o.primary} preferredFocus>
          <Text style={o.primaryText}>{at('permGo')}</Text>
        </Tap>
      }
    >
      <View aria-hidden style={s.disc}>
        <Icon.wifi width={64} height={64} />
      </View>
      <Text role="heading" aria-level={1} style={[s.title, { fontSize: 26 }]}>
        {at('permTitle')}
      </Text>
      <Text style={s.text}>{at('permText')}</Text>
      <Text style={s.note}>{at('permNote')}</Text>
    </Page>
  );
}

export function Denied({ onAddress }: { readonly onAddress: () => void }): ReactElement {
  const { lang } = useI18n();
  const at = appT(lang);
  return (
    <Page
      actions={
        <>
          <Tap
            onPress={() => {
              void Linking.openSettings();
            }}
            style={o.primary}
            preferredFocus
          >
            <Text style={o.primaryText}>{at('openSettings')}</Text>
          </Tap>
          <Button variant="ghost" style={o.other} onPress={onAddress}>
            {at('addByAddress')}
          </Button>
        </>
      }
    >
      <View aria-hidden style={s.disc}>
        <Icon.wifiOff width={64} height={64} style={{ color: color.ink3 }} />
      </View>
      <Text role="heading" aria-level={1} style={[s.title, { fontSize: 26 }]}>
        {at('deniedTitle')}
      </Text>
      <Text style={s.text}>{at('deniedText')}</Text>
    </Page>
  );
}
