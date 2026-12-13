// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { getJSON, sendWithin } from '../../../lib/api/http';
import { useI18n } from '../../../lib/i18n';
import { parseClock, parseUpdate, type StockSpeaker } from '../../../lib/install/stock';
import { RESTART_WAIT_MS, until, viaNetwork } from '../../../lib/install/network';
import { installT } from '../../../native/install/messages';
import { Tap } from '../../../ui/Tap';
import { sp } from './look';

interface Found extends StockSpeaker {
  ip: string;
}

function useStockInstall() {
  const { lang } = useI18n();
  const t = installT(lang);
  const [found, setFound] = useState<Found[]>([]);
  const [chosen, setChosen] = useState<Found | null>(null);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState('');
  const gone = useRef(false);
  useEffect(() => {
    gone.current = false;
    return () => {
      gone.current = true;
    };
  }, []);

  async function scan(): Promise<void> {
    setBusy(true);
    setFound([]);
    setStatus(t('preparing'));
    try {
      const list = await getJSON<Found[]>('/api/stock', '', 20000);
      setFound(list);
      setStatus(list.length > 0 ? '' : t('apNewEyebrow'));
    } catch {
      setStatus(t('failedTitle'));
    } finally {
      setBusy(false);
    }
  }

  async function install(p: Found): Promise<void> {
    setBusy(true);
    setStatus(t('preparing'));
    const path = `/api/stock/${encodeURIComponent(p.deviceID)}`;
    const sink = { cancelled: () => gone.current, phase: () => undefined, log: setStatus };
    try {
      const started = await viaNetwork(p.ip, sink, t, {
        stockInfo: async () => Promise.resolve(p),
        stockClock: async () =>
          parseClock((await getJSON<{ xml: string }>(`${path}?clock=true`, '')).xml),
        startInstall: async () => {
          setStatus(t('stAuthenticating'));
          await sendWithin(path, 'POST', {
            body: { confirm: true },
            speaker: '',
            timeoutMs: RESTART_WAIT_MS,
          });
          return true;
        },
        updateStatus: async () => parseUpdate((await getJSON<{ xml: string }>(path, '')).xml),
      });
      if (!started) return;
      setStatus(t('restarting'));
      const done = await until(
        sink,
        RESTART_WAIT_MS,
        async () => (await getJSON<{ done: boolean }>(`${path}?restart=true`, '')).done
      );
      setStatus(t(done ? 'doneTitle' : 'failedTitle'));
    } catch {
      setStatus(t('failedTitle'));
    } finally {
      setBusy(false);
      setChosen(null);
      setFound([]);
    }
  }

  return { found, chosen, setChosen, scan, install, status, busy, t };
}

export default function AddSpeaker(): ReactElement {
  const { found, chosen, setChosen, scan, install, status, busy, t } = useStockInstall();
  return (
    <View style={sp.rows}>
      {!busy && !chosen && (
        <Tap
          style={sp.row}
          onPress={() => {
            scan().catch(() => undefined);
          }}
        >
          <Text style={sp.name}>{t('another')}</Text>
        </Tap>
      )}
      {!busy &&
        !chosen &&
        found.map((p) => (
          <Tap key={p.deviceID} style={sp.row} onPress={() => setChosen(p)}>
            <Text style={sp.name}>
              {p.name} · {p.type} · {p.ip}
            </Text>
          </Tap>
        ))}
      {chosen && (
        <View style={sp.row}>
          <View style={sp.text}>
            <Text style={sp.name}>
              {chosen.name} · {chosen.type} · {chosen.ip}
            </Text>
            <Text style={sp.name}>{t(busy ? 'runText' : 'confirmText')}</Text>
          </View>
        </View>
      )}
      {chosen && !busy && (
        <View style={sp.row}>
          <Tap style={sp.pick} onPress={() => setChosen(null)}>
            <Text style={sp.nowText}>{t('cancel')}</Text>
          </Tap>
          <Tap
            style={sp.pick}
            onPress={() => {
              install(chosen).catch(() => undefined);
            }}
          >
            <Text style={sp.name}>{t('start')}</Text>
          </Tap>
        </View>
      )}
      {!!status && (
        <View style={sp.row}>
          <Text aria-live="polite" style={sp.name}>
            {status}
          </Text>
        </View>
      )}
    </View>
  );
}
