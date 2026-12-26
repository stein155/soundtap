// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { TitleStrip } from '../../shell/TitleStrip';
import { useEffect, useRef, useState, type ReactElement } from 'react';
import { ScrollView, Text, View } from 'react-native';
import { Button } from '../../components/atoms/Button';
import { Icon } from '../../components/atoms/Icon';
import { Note } from '../../components/atoms/Note';
import { TextField } from '../../components/atoms/TextField';
import { LabeledField } from '../../components/molecules/LabeledField';
import { ModelArt } from '../../components/molecules/ModelArt';
import { Picker } from '../../components/molecules/SelectField/Picker';
import { WifiPicker } from '../../components/organisms/settings/NetworkSettings';
import { AppShell } from '../../components/templates/AppShell';
import { getSettings, getWifiJoinFailed, saveSettings } from '../../lib/api';
import { LANGS, useI18n, type I18nKey } from '../../lib/i18n';
import { refusalText } from '../../lib/failure';
import { fitName, NAME_MAX_LENGTH } from '../../lib/limits';
import { clean } from '../../lib/text';
import { paragraph } from '../../ui/roles';
import { usedKeyboard } from '../../ui/Tap';
import { color } from '../../ui/tokens';
import { st } from './look';

// The speaker that served the page (an empty target addresses it, see lib/base.ts).
const LOCAL = '';

// Where people find the speakers once they are on the home network: the household's name,
// never a speaker's own .local name (ADR 0043).
const HOST = 'soundtap.local';

// The Wi-Fi manager's reasons for a failed join, and what to tell the person about each.
const JOIN_FAILED: Record<string, I18nKey> = {
  not_found: 'wifiFailNotFound',
  not_found_24: 'wifiFailNotFound24',
  pmf_required: 'wifiFailPmf',
  wpa3_required: 'wifiFailWpa3',
  wrong_password: 'wifiFailPassword',
  refused: 'wifiFailRefused',
  no_address: 'wifiFailAddress',
  timeout: 'wifiFailTimeout',
};

const STEPS = 2;

// The bar over both steps: which step this is, the language, and a line per step.
function StepBar({ step }: { readonly step: number }): ReactElement {
  const { t, lang, setLang } = useI18n();
  const [ring, setRing] = useState(false);
  return (
    <>
      <View style={st.bar}>
        <View style={st.side} />
        <Text {...paragraph} style={st.step}>
          {t('setupStep', { n: step, total: STEPS })}
        </Text>
        <View style={[st.lang, ring && st.langRing]}>
          <Text style={st.langText}>{LANGS.find((l) => l.code === lang)?.label}</Text>
          <Picker
            label={t('language')}
            value={lang}
            options={LANGS.map((l) => ({ value: l.code, label: l.label }))}
            onChange={setLang}
            style={st.langPick}
            focusedStyle={null}
            onFocusChange={(on) => setRing(on && usedKeyboard())}
          />
        </View>
      </View>
      <View aria-hidden style={st.steps}>
        {Array.from({ length: STEPS }, (_, i) => (
          <View key={i} style={[st.stepLine, i < step && st.done]} />
        ))}
      </View>
    </>
  );
}

// What to know before Connect: the phone loses the speaker, and where to find it after.
function PhoneNotice(): ReactElement {
  const { t } = useI18n();
  const [before, after] = t('setupPhoneLoses').split('{host}');
  return (
    <View style={st.notice}>
      <Icon.info
        width={18}
        height={18}
        aria-hidden="true"
        style={{ display: 'block', flexShrink: 0, marginTop: 1, color: color.ink3 }}
      />
      <Text {...paragraph} style={st.noticeText}>
        {before}
        <Text style={st.bold}>{HOST}</Text>
        {after}
      </Text>
    </View>
  );
}

// The speaker's name, read once from the speaker; the stored name fills the field unless
// the person already started typing. stored follows a save: it is the name the router lists
// the speaker under. Only a name the person changed is saved, and a
// refusal does not stop the Wi-Fi hand-over: a speaker that is already paired accepts only
// the Wi-Fi from a phone on its hotspot, and an unchanged pre-filled name used to block it.
// Setup always talks to the speaker serving this page, never a room picked earlier in the
// normal UI, hence the explicit '' target here and below.
function useSetupSpeaker() {
  const [name, setName] = useState('');
  const [edited, setEdited] = useState(false);
  const [stored, setStored] = useState('');
  const [model, setModel] = useState<string>();
  // The speaker's refusal of the name, kept to say why.
  const [nameFailed, setNameFailed] = useState<false | { err: unknown }>(false);
  const [joinFailed, setJoinFailed] = useState<I18nKey>();
  const typing = useRef(false);
  useEffect(() => {
    void getWifiJoinFailed(LOCAL).then((reason) => setJoinFailed(JOIN_FAILED[reason]));
    void getSettings(LOCAL).then((settings) => {
      setModel(settings?.model);
      if (!settings?.name) return;
      setStored(settings.name);
      if (!typing.current) setName(settings.name);
    });
  }, []);
  const type = (value: string) => {
    typing.current = true;
    setEdited(true);
    setName(value);
  };
  const saveName = async () => {
    const next = fitName(clean(name));
    setNameFailed(false);
    if (!edited || !next || next === stored) return;
    await saveSettings({ name: next }, LOCAL).then(
      () => {
        setStored(next);
        setName(next);
      },
      (err: unknown) => setNameFailed({ err })
    );
  };
  return { name, stored, type, model, nameFailed, joinFailed, saveName };
}

type Speaker = ReturnType<typeof useSetupSpeaker>;

// That the name was not saved and can be changed later, with the speaker's reason when it
// gave one.
function NameNotSaved({ err }: { readonly err: unknown }): ReactElement {
  const { t } = useI18n();
  const why = refusalText(err, t);
  return <Note>{why ? `${t('setupNameNotSaved')} (${why})` : t('setupNameNotSaved')}</Note>;
}

// Step 1: the speaker, and its name.
function NameStep({
  speaker,
  onNext,
}: {
  readonly speaker: Speaker;
  readonly onNext: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <View role="banner" style={st.head}>
        <StepBar step={1} />
        <View style={[st.intro, st.welcome]}>
          <View style={st.disc}>
            <View style={st.drawing}>
              <ModelArt model={speaker.model} />
            </View>
          </View>
          <Text role="heading" aria-level={1} style={[st.title, st.welcomeTitle]}>
            {t('setupWelcome')}
          </Text>
          <Text {...paragraph} style={[st.text, st.center]}>
            {t('setupTagline')}
          </Text>
        </View>
      </View>
      <View style={st.body}>
        <View style={st.first}>
          <LabeledField id="setup-name" label={t('name')}>
            <TextField
              id="setup-name"
              value={speaker.name}
              onChangeText={(text) => speaker.type(text)}
              placeholder={t('namePlaceholder')}
              maxLength={NAME_MAX_LENGTH}
              autoComplete="off"
            />
          </LabeledField>
        </View>
        <View style={st.foot}>
          <Button variant="stockholm" wide onPress={onNext}>
            {t('setupNext')}
          </Button>
        </View>
      </View>
    </>
  );
}

// Step 2: the home network. Nothing here may need the internet.
function WifiStep({ speaker }: { readonly speaker: Speaker }): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <View role="banner" style={st.head}>
        <StepBar step={2} />
        <View style={st.intro}>
          {speaker.name !== '' && (
            <Text numberOfLines={1} {...paragraph} style={st.name}>
              {speaker.name}
            </Text>
          )}
          <Text role="heading" aria-level={1} style={st.title}>
            {t('setupWifiTitle')}
          </Text>
          <Text {...paragraph} style={st.text}>
            {t('setupWifiBody', { host: HOST })}
          </Text>
        </View>
      </View>
      <View style={st.body}>
        {speaker.joinFailed && (
          <View style={st.first}>
            <Note>{t(speaker.joinFailed)}</Note>
          </View>
        )}
        <WifiPicker
          network={null}
          speaker={LOCAL}
          beforeConnect={speaker.saveName}
          fixedSurvey
          docked
          device={speaker.stored}
          notice={
            <>
              {speaker.nameFailed !== false && <NameNotSaved err={speaker.nameFailed.err} />}
              <PhoneNotice />
            </>
          }
        />
      </View>
    </>
  );
}

// First run, on the speaker's own SoundTap-Setup access point (?setup=wifi), in two steps:
// name the speaker, then put it on the home network. Each step is a column down to its
// button at the bottom of the screen.
export function SetupPage(): ReactElement {
  const speaker = useSetupSpeaker();
  const [step, setStep] = useState(1);
  return (
    <AppShell
      page={
        <>
          <TitleStrip />
          <ScrollView style={st.page} contentContainerStyle={st.pageIn}>
            {step === 1 ? (
              <NameStep speaker={speaker} onNext={() => setStep(2)} />
            ) : (
              <WifiStep speaker={speaker} />
            )}
          </ScrollView>
        </>
      }
    />
  );
}
