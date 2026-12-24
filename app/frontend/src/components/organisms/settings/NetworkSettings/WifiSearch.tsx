// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Icon } from '../../../atoms/Icon';
import { Hint } from '../../../atoms/Hint';
import { SubPage } from '../../../molecules/Accordion';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SheetEmpty } from '../../../molecules/SheetEmpty';
import { useI18n } from '../../../../lib/i18n';
import type { WifiNetwork } from '../../../../lib/types';
import { JoinSheet, type SheetTarget } from './JoinSheet';
import { SignalGlyph } from './SignalGlyph';
import { Glyph, PickRow, RowText, Trail } from './parts';
import { asDiv, color } from '../../../../ui/tokens';
import { Searching } from './Searching';
import { useWifiSurvey } from './useWifiSurvey';

// The two buttons under "nothing found", as wide as the page's other buttons (the empty
// state keeps 24 for itself).
const s = StyleSheet.create({ ways: { ...asDiv, gap: 10, marginHorizontal: -24 } });

// One network nearby: its signal, its name, a lock when it has a password.
function NetworkRow({
  network,
  onPick,
}: {
  readonly network: WifiNetwork;
  readonly onPick: () => void;
}) {
  const { t } = useI18n();
  return (
    <PickRow onPress={onPick}>
      <Glyph>
        <SignalGlyph signal={network.signal ?? ''} size={22} strokeWidth={1.8} color={color.ink3} />
      </Glyph>
      <RowText>{network.ssid}</RowText>
      <Trail>
        {network.secure && (
          <Icon.lock
            width={16}
            height={16}
            role="img"
            aria-label={t('wifiSecured')}
            style={{ display: 'block', color: color.ink3 }}
          />
        )}
        <Icon.chevron
          width={18}
          height={18}
          aria-hidden="true"
          style={{ display: 'block', color: color.ink3 }}
        />
      </Trail>
    </PickRow>
  );
}

// The survey's answer: the networks nearby, or why there are none.
function Nearby({
  survey,
  onPick,
  onOther,
}: {
  readonly survey: ReturnType<typeof useWifiSurvey>;
  readonly onPick: (network: WifiNetwork) => void;
  readonly onOther: () => void;
}) {
  const { t } = useI18n();
  const networks = survey.networks ?? [];
  if (survey.scanning && networks.length === 0) return <Searching>{t('wifiSearching')}</Searching>;
  // Nothing found, as any search says it, with both ways on.
  if (networks.length === 0 && !survey.failed)
    return (
      <SheetEmpty
        icon="wifi"
        title={t('wifiNoNetworks')}
        action={
          <View style={s.ways}>
            <Button variant="stockholm" onPress={survey.refresh}>
              {t('wifiSearchAgain')}
            </Button>
            <Button variant="ghost" onPress={onOther}>
              {t('wifiOther')}
            </Button>
          </View>
        }
      >
        {t('wifiNoNetworksHint')}
      </SheetEmpty>
    );
  return (
    <>
      {survey.failed && <Hint>{t('wifiScanFailed')}</Hint>}
      {networks.length > 0 && (
        <SetMenu title={t('wifiNearby')}>
          {networks.map((n) => (
            <NetworkRow key={n.ssid} network={n} onPick={() => onPick(n)} />
          ))}
        </SetMenu>
      )}
      <SetMenu>
        <SetItem icon="plus" label={t('wifiOther')} onPress={onOther} />
      </SetMenu>
    </>
  );
}

// Find a network: what the speaker hears around it (search again from the header), and a
// row for a network that does not show up. A network opens a sheet for its password.
export function WifiSearch({
  speaker,
  current,
  onBack,
}: {
  readonly speaker: string;
  // The network in use, left out of the list.
  readonly current?: string | undefined;
  readonly onBack: () => void;
}): ReactElement {
  const { t } = useI18n();
  const survey = useWifiSurvey(speaker);
  const [target, setTarget] = useState<SheetTarget | null>(null);
  const visible = {
    ...survey,
    networks: survey.networks?.filter((n) => n.ssid !== '' && n.ssid !== current) ?? null,
  };
  return (
    <SubPage
      open
      onBack={onBack}
      title={t('wifiFind')}
      action={{
        icon: 'refresh',
        label: t('wifiSearchAgain'),
        onPress: survey.refresh,
        disabled: survey.scanning,
      }}
    >
      <Nearby
        survey={visible}
        onPick={(network) => setTarget({ network })}
        onOther={() => setTarget({ other: true })}
      />
      <JoinSheet target={target} speaker={speaker} onClose={() => setTarget(null)} />
    </SubPage>
  );
}
