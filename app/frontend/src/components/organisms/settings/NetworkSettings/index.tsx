// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { TextButton } from '../../../atoms/TextButton';
import { Icon } from '../../../atoms/Icon';
import {
  dismissWifiFellBack,
  forgetWifi,
  getSavedWifi,
  getWifiFellBack,
  type SavedWifi,
} from '../../../../lib/api';
import { Hint } from '../../../atoms/Hint';
import { useI18n, type I18nKey, type TranslateFn } from '../../../../lib/i18n';
import type { NetworkInfo } from '../../../../lib/types';
import { SignalGlyph } from './SignalGlyph';
import { GLYPH, Glyph, Row, RowText } from './parts';
import { color } from '../../../../ui/tokens';
import { WifiPicker } from './WifiPicker';
import { WifiSearch } from './WifiSearch';

export { WifiPicker };

const SIGNAL_LABEL: Partial<Record<string, I18nKey>> = {
  excellent: 'sigExcellent',
  good: 'sigGood',
  fair: 'sigFair',
  poor: 'sigPoor',
};

const WIFI_FAIL: Partial<Record<string, I18nKey>> = {
  not_found: 'wifiFailNotFound',
  pmf_required: 'wifiFailPmf',
  wpa3_required: 'wifiFailWpa3',
  wrong_password: 'wifiFailPassword',
  refused: 'wifiFailRefused',
  no_address: 'wifiFailAddress',
  timeout: 'wifiFailTimeout',
};

// "Signal good · 192.0.2.21": the signal in words and the address, each when known.
function statusLine(n: NetworkInfo, t: TranslateFn): string {
  const word = n.signal && SIGNAL_LABEL[n.signal];
  const signal = word ? t('wifiSignalIs', { level: t(word).toLocaleLowerCase() }) : '';
  return [n.type === 'ethernet' ? t('ethernetLabel') : signal, n.ip].filter(Boolean).join(' · ');
}

// The connection's name: wired, or the Wi-Fi network it is on.
function connectionName(network: NetworkInfo, wired: boolean, t: TranslateFn): string {
  if (wired) return t('ethernetLabel');
  return network.ssid || t('wifiLabel');
}

// What to know about a working connection: wired, or a weak Wi-Fi signal.
function Diagnosis({
  wired,
  poor,
}: {
  readonly wired: boolean;
  readonly poor: boolean;
}): ReactElement | null {
  const { t } = useI18n();
  if (wired) return <Hint>{t('netDiagWired')}</Hint>;
  return poor ? <Hint>{t('netDiagPoor')}</Hint> : null;
}

// The connection in use: the network, its signal and address. On Ethernet there is no
// SSID, and saying so is the diagnosis for "my Wi-Fi settings do nothing".
function NetworkStatus({ network }: { readonly network: NetworkInfo | null }) {
  const { t } = useI18n();
  const wired = network?.type === 'ethernet';
  return (
    <>
      <SetMenu title={t('wifiConnectedTo')}>
        <Row>
          <Glyph>
            {wired ? (
              <Icon.link {...GLYPH} style={{ display: 'block', color: color.ink3 }} />
            ) : (
              <SignalGlyph
                signal={network?.signal ?? ''}
                size={22}
                strokeWidth={1.8}
                color={color.ink3}
              />
            )}
          </Glyph>
          <RowText current detail={network ? statusLine(network, t) : undefined}>
            {network ? connectionName(network, wired, t) : t('notConnected')}
          </RowText>
        </Row>
      </SetMenu>
      {network?.ip ? (
        <Diagnosis wired={wired} poor={network.signal === 'poor'} />
      ) : (
        <Hint error>{t('netDiagNoIP')}</Hint>
      )}
    </>
  );
}

// New settings that did not join: the speaker went back to its last network, and says why
// once, until dismissed.
function FellBackNotice({
  speaker,
  initial,
}: {
  readonly speaker: string;
  readonly initial: string;
}): ReactElement | null {
  const { t } = useI18n();
  const [reason, setReason] = useState(initial);
  const why = WIFI_FAIL[reason];
  if (!why) return null;
  const dismiss = () => {
    setReason('');
    void dismissWifiFellBack(speaker).catch(() => undefined); // it shows again on the next visit
  };
  return (
    <>
      <Hint error role="status" followed>
        {t('wifiFellBack')} {t(why)}
      </Hint>
      <TextButton onPress={dismiss}>{t('close')}</TextButton>
    </>
  );
}

// The networks the speaker remembers and joins on its own when in range. The one in use
// has no Forget: the speaker would only join it again.
function SavedNetworks({
  network,
  speaker,
  speakerName,
  initial,
}: {
  readonly network: NetworkInfo | null;
  readonly speaker: string;
  readonly speakerName: string;
  readonly initial: SavedWifi[];
}) {
  const { t } = useI18n();
  const [saved, setSaved] = useState(initial);
  const [error, setError] = useState('');
  const others = saved.filter((n) => n.ssid !== network?.ssid);
  if (others.length === 0) return null;
  const forget = async (id: string) => {
    setError('');
    try {
      await forgetWifi(id, speaker);
      setSaved((list) => list.filter((n) => n.id !== id));
    } catch (err) {
      // Still listed: nothing was forgotten. Say so, and whether the speaker said no.
      const status =
        typeof err === 'object' && err !== null && 'status' in err && typeof err.status === 'number'
          ? err.status
          : undefined;
      const refused = status !== undefined && status >= 400 && status < 500;
      setError(t(refused ? 'actionRefused' : 'actionFailed', { name: speakerName }));
    }
  };
  return (
    <>
      <SetMenu title={t('wifiSavedNetworks')}>
        {others.map((n) => (
          <Row key={n.id}>
            <Glyph>
              <Icon.home {...GLYPH} style={{ display: 'block', color: color.ink3 }} />
            </Glyph>
            <RowText>{n.ssid}</RowText>
            <TextButton
              style={{ alignSelf: 'center' }}
              label={`${t('wifiForget')} ${n.ssid}`}
              onPress={() => {
                void forget(n.id);
              }}
            >
              {t('wifiForget')}
            </TextButton>
          </Row>
        ))}
      </SetMenu>
      {error !== '' && (
        <Hint error role="alert">
          {error}
        </Hint>
      )}
    </>
  );
}

// What the speaker remembers of its networks: the ones it joins on its own, and why new
// settings did not take, if they did not. undefined until it has said.
interface Remembered {
  networks: SavedWifi[];
  fellBack: string;
}

function useRemembered(speaker: string): Remembered | undefined {
  const [read, setRead] = useState<{ speaker: string; remembered: Remembered } | null>(null);
  useEffect(() => {
    let current = true;
    void Promise.all([getSavedWifi(speaker), getWifiFellBack(speaker)]).then(
      ([networks, fellBack]) => {
        if (current) setRead({ speaker, remembered: { networks, fellBack } });
      }
    );
    return () => {
      current = false;
    };
  }, [speaker]);
  return read?.speaker === speaker ? read.remembered : undefined;
}

// The page while the speaker's answer is on its way: what it is on, then a group of rows.
const LOADING_ROWS: readonly number[] = [1, 1];

// The Wi-Fi page of a speaker: what it is on, the networks it remembers and a row that
// opens the page for finding another network. No survey runs until it is opened. The page
// shows once the speaker has said what it remembers: the saved networks came in between
// the network in use and the row below it, and pushed that row down, a moment after the
// page opened; why new settings did not take came in above everything.
export function NetworkSettings({
  network,
  speaker,
  speakerName,
}: {
  readonly network: NetworkInfo | null;
  readonly speaker: string;
  readonly speakerName: string;
}): ReactElement {
  const { t } = useI18n();
  const [finding, setFinding] = useState(false);
  const remembered = useRemembered(speaker);
  if (finding)
    return (
      <WifiSearch speaker={speaker} current={network?.ssid} onBack={() => setFinding(false)} />
    );
  if (!remembered) return <SettingsLoading groups={LOADING_ROWS} />;
  return (
    <>
      <FellBackNotice speaker={speaker} initial={remembered.fellBack} />
      <NetworkStatus network={network} />
      <SavedNetworks
        network={network}
        speaker={speaker}
        speakerName={speakerName}
        initial={remembered.networks}
      />
      <SetMenu>
        <SetItem icon="plus" label={t('wifiFind')} onPress={() => setFinding(true)} />
      </SetMenu>
    </>
  );
}
