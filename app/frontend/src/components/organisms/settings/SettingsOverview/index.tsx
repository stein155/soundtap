// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Platform, StyleSheet, Text, View } from 'react-native';
import { InlineLink } from '../../../../ui/InlineLink';
import { paragraph } from '../../../../ui/roles';
import { asDiv, color, inheritFont, leading } from '../../../../ui/tokens';
import { useEffect, useEffectEvent, useState, type ReactElement } from 'react';
import { Hint } from '../../../atoms/Hint';
import type { IconName } from '../../../atoms/Icon';
import { Note } from '../../../atoms/Note';
import { Accordion, PageBody, useAccordionGroup } from '../../../molecules/Accordion';
import { ChoiceList } from '../../../molecules/ChoiceList';
import { SetItem, SetSwitch } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { useHouseholdPrefs } from '../../../../hooks/useHouseholdPrefs';
import { useUpdateAvailable } from '../../../../hooks/useUpdateAvailable';
import { useI18n, LANGS } from '../../../../lib/i18n';
import { getVersion } from '../../../../lib/api';
import { absolute } from '../../../../lib/origin';
import { versionLabel } from '../../../../lib/version';
import type { VersionInfo } from '../../../../lib/types';
import { speakerArg, type Room } from '../../../../hooks/useRooms';
import { FieldRow } from '../../../molecules/FieldRow';
import { ModelArt } from '../../../molecules/ModelArt';

// The model as it fits on one line next to the speaker's name: "SoundTouch 10",
// "Wireless Link".
const shortModel = (model?: string) =>
  (model || '').replace(/^SoundTouch Wireless Link(?: Adapter)?$/u, 'Wireless Link');

type OverviewSection = 'language' | 'about';

interface Props {
  readonly rooms: Room[];
  readonly onSpeaker: (id: string) => void;
  readonly onIntegrations: () => void;
}

// The first level of settings, as Stockholm's: every speaker, then the household's
// settings, then this app's own, each a group with its title.
export function SettingsOverview({ rooms, onSpeaker, onIntegrations }: Props): ReactElement {
  const { t, lang, setLang, langFailed } = useI18n();
  const section = useAccordionGroup<OverviewSection>();
  const prefs = useHouseholdPrefs(rooms);
  return (
    <>
      <SetMenu title={t('speakers')}>
        {rooms.map((room) => (
          <SpeakerRow key={room.id} room={room} onOpen={() => onSpeaker(room.id)} />
        ))}
      </SetMenu>
      <SetMenu title={t('household')}>
        <SetItem
          icon="link"
          label={t('integrations')}
          meta={integrationsSummary(prefs, t('off'))}
          onPress={onIntegrations}
        />
      </SetMenu>
      <SetMenu title={t('thisApp')}>
        <Accordion
          {...section('language')}
          icon="globe"
          title={t('language')}
          summary={LANGS.find((l) => l.code === lang)?.label}
        >
          <ChoiceList
            label={t('language')}
            value={lang}
            options={LANGS.map((l) => ({ value: l.code, label: l.label }))}
            onChange={setLang}
          />
          {langFailed && (
            <Hint error role="alert">
              {t('languageFailed')}
            </Hint>
          )}
        </Accordion>
        <Accordion {...section('about')} icon="info" title={t('about')}>
          <About rooms={rooms} />
        </Accordion>
      </SetMenu>
    </>
  );
}

// A speaker's row: its drawing, its name, and under it the model or that it is offline; an
// Update badge when a newer release is out.
function SpeakerRow({ room, onOpen }: { readonly room: Room; readonly onOpen: () => void }) {
  const { t } = useI18n();
  const speaker = speakerArg(room);
  const [version, setVersion] = useState<VersionInfo | null>(null);
  useEffect(() => {
    if (!room.online) return undefined;
    let live = true;
    void getVersion(speaker).then((v) => live && setVersion(v));
    return () => {
      live = false;
    };
  }, [speaker, room.online]);
  const newer = useUpdateAvailable(speaker, version);
  // Every speaker serves the same app, so the list names no speaker as "this one".
  const model = shortModel(room.model);
  return (
    <SetItem
      art={<ModelArt model={room.model} />}
      label={room.name}
      desc={room.online ? model : t('offline')}
      badge={newer === true ? t('updateBadge') : undefined}
      onPress={onOpen}
    />
  );
}

// A text page's type, as Stockholm's About: under the speakers, apart from them.
const about = StyleSheet.create({
  box: { ...asDiv, gap: 10, paddingTop: 4 },
  text: { ...inheritFont, fontSize: 14, lineHeight: leading(14, 1.5), color: color.ink },
});

// Every speaker as Stockholm's About lists them, each under its name: model, IP address and
// the software it runs; then the licence, and that SoundTap is not Bose's.
function About({ rooms }: { readonly rooms: Room[] }) {
  const { t } = useI18n();
  const [versions, setVersions] = useState<Record<string, string>>({});
  // Read again when the online set changes, not on every render: the page hands over a new
  // rooms array each time, and each one used to ask every speaker again and drop the answers
  // still on their way.
  const online = rooms.filter((r) => r.online).map((r) => [r.id, speakerArg(r)] as const);
  const key = JSON.stringify(online);
  const readVersions = useEffectEvent((live: () => boolean) => {
    for (const [id, speaker] of online) {
      void getVersion(speaker).then(
        (v) => live() && setVersions((all) => ({ ...all, [id]: versionLabel(v) }))
      );
    }
  });
  useEffect(() => {
    let live = true;
    readVersions(() => live);
    return () => {
      live = false;
    };
  }, [key]);
  return (
    <>
      {rooms.map((room) => (
        <SetMenu key={room.id} title={room.name}>
          <FieldRow label={t('upModel')} layout="value">
            {shortModel(room.model)}
          </FieldRow>
          <FieldRow label={t('ipAddress')} layout="value">
            {room.online ? room.ip : t('offline')}
          </FieldRow>
          {Boolean(versions[room.id]) && (
            <FieldRow label={t('upFirmware')} layout="value">
              {versions[room.id]}
            </FieldRow>
          )}
        </SetMenu>
      ))}
      <View style={about.box}>
        <Text {...paragraph} style={about.text}>
          {t('aboutLicense')}
        </Text>
        <Text {...paragraph} style={about.text}>
          {t('aboutNotBose')}
        </Text>
        {Platform.OS === 'web' && (
          <Text {...paragraph} style={about.text}>
            {t('donationPurpose')}{' '}
            <InlineLink href="https://github.com/sponsors/stein155">
              {t('supportSoundTap')}
            </InlineLink>
          </Text>
        )}
      </View>
    </>
  );
}

// What is switched on, in one line: "Spotify · AirPlay · MQTT".
function integrationsSummary(
  { integrations, mqttHost }: ReturnType<typeof useHouseholdPrefs>,
  off: string
) {
  if (!integrations) return undefined;
  return (
    [integrations.spotify && 'Spotify', integrations.airplay && 'AirPlay', mqttHost && 'MQTT']
      .filter(Boolean)
      .join(' · ') || off
  );
}

// What SoundTap connects to outside the speakers: the receivers phones and apps play to
// (music services), and the smart-home systems that see and steer the speakers. Every
// row says on or off and opens a page of its own.
export type Receiver = 'spotify' | 'airplay' | 'applehome';

// Where Home Assistant's SoundTap integration lives.
const HA_INTEGRATION = 'https://github.com/stein155/soundtap-ha';

// The page that explains the HTTP API (app/internal/web/docs.html); every speaker serves it.
const API_REFERENCE = '/api/docs';

// Each receiver's glyph, the same on its row in the list and on its switch.
const RECEIVER_ICON: Record<Receiver, IconName> = {
  spotify: 'spotify',
  airplay: 'airplay',
  applehome: 'home',
};

// The Integrations page's groups, by how many rows each has: the receivers, then the rest.
const INTEGRATION_ROWS: readonly number[] = [2, 4];
const ONE_ROW: readonly number[] = [1];

export function Integrations({
  rooms,
  onOpen,
}: {
  readonly rooms: Room[];
  readonly onOpen: (page: Receiver | 'mqtt') => void;
}): ReactElement {
  const { t } = useI18n();
  const { integrations, mqttHost } = useHouseholdPrefs(rooms);
  const state = (on: boolean) => (on ? t('stateOn') : t('off'));
  // Every row said Off until the speaker had answered.
  if (!integrations) return <SettingsLoading groups={INTEGRATION_ROWS} />;
  return (
    <>
      <SetMenu title={t('services')}>
        <SetItem
          icon={RECEIVER_ICON.spotify}
          label="Spotify Connect"
          meta={state(integrations.spotify)}
          onPress={() => onOpen('spotify')}
        />
        <SetItem
          icon={RECEIVER_ICON.airplay}
          label="AirPlay"
          meta={state(integrations.airplay)}
          onPress={() => onOpen('airplay')}
        />
      </SetMenu>
      <SetMenu title={t('integrationsMore')}>
        <SetItem
          icon={RECEIVER_ICON.applehome}
          label="Apple Home"
          meta={state(integrations.airplay)}
          onPress={() => onOpen('applehome')}
        />
        {/* Home Assistant talks to the speakers through its own SoundTap integration, which
            is installed in Home Assistant: the row opens that project in the browser. */}
        <SetItem
          icon="homeAssistant"
          label="Home Assistant"
          desc={t('haIntegrationDesc')}
          plain
          href={HA_INTEGRATION}
        />
        <SetItem
          icon="mqtt"
          label={t('page_mqtt')}
          meta={mqttHost || t('off')}
          desc={t('mqttHubsDesc')}
          plain
          onPress={() => onOpen('mqtt')}
        />
        <SetItem
          icon="code"
          label="SoundTap API"
          desc={t('apiDesc')}
          plain
          href={absolute(API_REFERENCE)}
        />
      </SetMenu>
    </>
  );
}

// One receiver's page: what switching it off does, at the top as every page's explanation,
// then its switch. Apple Home finds the speakers through the AirPlay receiver, so its page
// holds the AirPlay switch.
export function Integration({
  rooms,
  which,
}: {
  readonly rooms: Room[];
  readonly which: Receiver;
}): ReactElement {
  const { t } = useI18n();
  const prefs = useHouseholdPrefs(rooms);
  const { integrations } = prefs;
  // Not one speaker took the last change: the switch went back, and says why.
  const [failed, setFailed] = useState(false);
  const key = which === 'spotify' ? 'spotify' : 'airplay';
  const hint = {
    spotify: 'spotifyHint',
    airplay: 'airplayHint',
    applehome: 'appleHomeHint',
  } as const;
  return (
    <PageBody>
      <Note intro>{t(hint[which])}</Note>
      {/* The switch waits for the speaker's answer: it is not known to be on or off before. */}
      {integrations ? (
        <SetMenu>
          <SetSwitch
            icon={RECEIVER_ICON[which]}
            label={
              { spotify: 'Spotify Connect', airplay: 'AirPlay', applehome: 'Apple Home' }[which]
            }
            on={integrations[key]}
            onToggle={() => {
              setFailed(false);
              void prefs
                .saveIntegrations({ ...integrations, [key]: !integrations[key] })
                .then((ok) => setFailed(!ok));
            }}
          />
          {failed && (
            <Hint error role="alert">
              {t('saveFailed')}
            </Hint>
          )}
        </SetMenu>
      ) : (
        <SettingsLoading groups={ONE_ROW} titled={false} />
      )}
    </PageBody>
  );
}
