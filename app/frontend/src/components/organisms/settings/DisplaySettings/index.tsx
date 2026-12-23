// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { FormSection } from '../../../atoms/FormSection';
import { Hint } from '../../../atoms/Hint';
import { Note } from '../../../atoms/Note';
import { SetSwitch } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SegmentedControl } from '../../../molecules/SegmentedControl';
import { useI18n } from '../../../../lib/i18n';
import type { DisplayConfig } from '../../../../lib/types';
import { StyleSheet, Text, View } from 'react-native';
import { asDiv, color, gutter, inheritFont, weight } from '../../../../ui/tokens';

const s = StyleSheet.create({
  // The standby screen as the speaker shows it: the time alone, light on black. Its edge
  // is for the dark theme's page, which is nearly as black.
  preview: {
    ...asDiv,
    height: 92,
    marginBottom: 4,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 7,
    backgroundColor: '#111',
    boxShadow: `inset 0 0 0 1px ${color.border}`,
  },
  time: {
    ...inheritFont,
    fontSize: 34,
    ...weight(500),
    letterSpacing: 34 * 0.04,
    color: 'rgba(255, 255, 255, 0.8)',
  },
  // A card's inside with room around its controls (the clock format).
  pad: { ...asDiv, paddingTop: 14, paddingHorizontal: gutter, paddingBottom: 16 },
});

// The time as the standby screen draws it: hours and minutes, without AM/PM beside it.
export function clockText(at: Date, hour12: boolean): string {
  const h = at.getHours();
  // 0 and 12 o'clock both read 12 on a 12-hour clock.
  const hour = hour12 ? String(h % 12 === 0 ? 12 : h % 12) : String(h).padStart(2, '0');
  return `${hour}:${String(at.getMinutes()).padStart(2, '0')}`;
}

// The standby screen as it shows now, moved on while the page stays open; a few seconds
// late at most.
function ClockPreview({ hour12 }: { readonly hour12: boolean }) {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = setInterval(() => setNow(new Date()), 5000);
    return () => clearInterval(id);
  }, []);
  return (
    <View aria-hidden style={s.preview}>
      <Text style={s.time}>{clockText(now, hour12)}</Text>
    </View>
  );
}

// The ST20 standby screen: the time alone, as stock's, in the zone of the browser that
// saves these settings. No brightness: stock's clock does not dim, and walks against
// burn-in instead. Every change goes to the speaker at once.
export function DisplaySettings({
  config,
  onChange,
}: {
  readonly config: DisplayConfig;
  readonly onChange: (patch: Partial<DisplayConfig>) => void;
}): ReactElement {
  const { t } = useI18n();
  const clockOn = !config.clockOff;
  return (
    <>
      <Note intro>{t('displayIntro')}</Note>
      {clockOn && <ClockPreview hour12={config.hour12} />}
      <SetMenu>
        <SetSwitch
          icon="clock"
          on={clockOn}
          label={t('standbyClock')}
          onToggle={() => onChange({ clockOff: clockOn })}
        />
      </SetMenu>
      {clockOn && (
        <SetMenu title={t('displayClock')}>
          <View style={s.pad}>
            <FormSection>{t('clockFormat')}</FormSection>
            <SegmentedControl
              label={t('clockFormat')}
              value={config.hour12}
              options={[
                { value: false, label: t('hour24') },
                { value: true, label: t('hour12') },
              ]}
              onChange={(hour12) => onChange({ hour12 })}
            />
          </View>
        </SetMenu>
      )}
      <Hint>{t('displayLive')}</Hint>
    </>
  );
}
