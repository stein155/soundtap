// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { Button, ButtonLink } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { SetSwitch } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SheetHead } from '../../../molecules/SheetHead';
import { SheetModal } from '../../../molecules/SheetModal';
import { useI18n } from '../../../../lib/i18n';
import { useSpeakerResource } from '../../../../hooks/speaker/resource';
import { ensureResource } from '../../../../hooks/speaker/store';
import { enableCrashReports, recordCrashReport, saveSettings } from '../../../../lib/api';
import type { CrashReport } from '../../../../lib/types';
import { placed } from '../../../../ui/placed';
import { PageBoxesContext, usePageBox } from '../../../../ui/pageSlot';
import { paragraph } from '../../../../ui/roles';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import {
  asDiv,
  asTextBlock,
  color,
  inheritFont,
  leading,
  mono,
  radius,
  radiusSm,
  safeBottom,
  weight,
  wrapAnywhere,
} from '../../../../ui/tokens';

const s = StyleSheet.create({
  notice: {
    ...asDiv,
    flexDirection: 'column',
    gap: 12,
    paddingVertical: 14,
    paddingHorizontal: 16,
    borderRadius: radius,
    backgroundColor: color.surface2,
  },
  // The action, with the way out of it under it, outlined and as wide.
  actions: { ...asDiv, gap: 8 },
  full: { width: '100%' },
  body: { ...asDiv, flexShrink: 1, paddingTop: 6, paddingHorizontal: 16, paddingBottom: 20 },
  intro: {
    ...asTextBlock,
    ...inheritFont,
    marginBottom: 16,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink3,
  },
  // Under the report, however long it is.
  bar: {
    ...asDiv,
    flexShrink: 0,
    gap: 10,
    paddingTop: 12,
    paddingHorizontal: 16,
    paddingBottom: safeBottom(28),
    backgroundColor: color.surface,
    boxShadow: `0 -1px 0 ${color.border}`,
  },
  // The report as it will leave: kept as written, scrolled rather than reflowed.
  preview: {
    flexGrow: 0,
    flexShrink: 1,
    maxHeight: 264,
    borderWidth: 1,
    borderStyle: 'solid',
    borderColor: color.borderStrong,
    borderRadius: radiusSm,
    backgroundColor: color.surface,
  },
  previewIn: { padding: 12 },
  code: {
    ...mono,
    ...wrapAnywhere,
    fontSize: 12,
    lineHeight: leading(12, 1.45),
    color: color.ink,
  },
  codeTitle: { ...weight(700), marginBottom: 17 },
});

// The report word for word, over the page, with its two ways on always in sight. Closing it
// leaves the crash as it was.
function ReportSheet({
  crash,
  open,
  onClose,
  onDone,
}: {
  readonly crash: CrashReport;
  readonly open: boolean;
  readonly onClose: () => void;
  readonly onDone: (outcome: 'reported' | 'dismissed') => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onClose} label={t('crashReportTitle')} frame="speakers">
      {(close) => (
        <>
          <SheetHead title={t('crashReportTitle')} onClose={close} />
          <View style={s.body}>
            <Text {...paragraph} style={s.intro}>
              {t('crashReportPreview')}
            </Text>
            <ScrollView
              role="region"
              aria-label={t('crashReportBodyLabel')}
              style={s.preview}
              contentContainerStyle={s.previewIn}
            >
              <Text testID="crash-title" style={[s.code, s.codeTitle]}>
                {crash.title}
              </Text>
              <Text testID="crash-body" style={s.code}>
                {crash.body}
              </Text>
            </ScrollView>
          </View>
          <View style={s.bar}>
            <ButtonLink variant="stockholm" href={crash.url} onPress={() => onDone('reported')}>
              {t('crashReportOpen')}
            </ButtonLink>
            <Button variant="ghost" style={s.full} onPress={() => onDone('dismissed')}>
              {t('crashReportDismiss')}
            </Button>
          </View>
        </>
      )}
    </SheetModal>
  );
}

// The owner's opt-in to crash reports (ADR 0126), on the System page. Off by default; on
// waits for a press on the speaker, which the press prompt asks for, and off does not.
export function CrashReportSwitch({
  speaker,
  on,
  onChange,
}: {
  readonly speaker: string;
  readonly on: boolean;
  readonly onChange: (on: boolean) => void;
}): ReactElement {
  const { t } = useI18n();
  const [failed, setFailed] = useState(false);
  const toggle = async () => {
    setFailed(false);
    try {
      await (on ? saveSettings({ crashReports: false }, speaker) : enableCrashReports(speaker));
      onChange(!on);
    } catch {
      setFailed(true);
    }
  };
  return (
    <>
      <SetMenu title={t('crashReportsTitle')}>
        <SetSwitch
          icon="code"
          on={on}
          label={t('crashReportsSetting')}
          desc={t('crashReportsSettingHint')}
          onToggle={() => {
            void toggle();
          }}
        />
      </SetMenu>
      {failed && (
        <Hint error role="alert">
          {t('crashReportsSettingFailed')}
        </Hint>
      )}
    </>
  );
}

// A crash on the speaker, offered for a report once the owner turned reports on. The
// report is shown word for word before it leaves; it leaves only as the link the owner
// opens on GitHub, and is sent only when they submit it there. Reported or dismissed, the
// speaker does not offer that crash again.
export function CrashNotice({
  speaker,
  enabled,
}: {
  readonly speaker: string;
  readonly enabled: boolean;
}): ReactElement | null {
  const { t } = useI18n();
  // Read with the rest of the speaker page (useSpeakerSettings), so it is there when the page
  // shows instead of pushing it down a moment later.
  const held = useSpeakerResource('crash', speaker);
  // Shown on its own, it asks itself; with the page's read under way, that read is shared.
  useEffect(() => {
    if (enabled) void ensureResource('crash', speaker);
  }, [speaker, enabled]);
  const [handled, setHandled] = useState<string | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const { own, margin, onY } = usePageBox('card');
  const crash = held?.report;
  if (!enabled || !crash) return null;
  const offered = crash.id !== handled;
  const done = (outcome: 'reported' | 'dismissed') => {
    setHandled(crash.id);
    setPreviewing(false);
    // On failure the speaker offers it again next time, which is the safe side.
    void recordCrashReport(crash.id, outcome, speaker).catch(() => undefined);
  };
  return (
    <>
      {offered && (
        <View
          role="region"
          {...placed(onY)}
          aria-label={t('crashReportAction')}
          style={[s.notice, own && { marginTop: margin }]}
        >
          <PageBoxesContext.Provider value={null}>
            <Hint role="status">{t('crashReportFound')}</Hint>
            <View style={s.actions}>
              <Button variant="stockholm" onPress={() => setPreviewing(true)}>
                {t('crashReportAction')}
              </Button>
              <Button variant="ghost" style={s.full} onPress={() => done('dismissed')}>
                {t('crashReportDismiss')}
              </Button>
            </View>
          </PageBoxesContext.Provider>
        </View>
      )}
      <ReportSheet
        crash={crash}
        open={previewing && offered}
        onClose={() => setPreviewing(false)}
        onDone={done}
      />
    </>
  );
}
