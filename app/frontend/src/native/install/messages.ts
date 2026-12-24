// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import af from './lang/af';
import cs from './lang/cs';
import da from './lang/da';
import de from './lang/de';
import el from './lang/el';
import es from './lang/es';
import fi from './lang/fi';
import fr from './lang/fr';
import hu from './lang/hu';
import it from './lang/it';
import ja from './lang/ja';
import ko from './lang/ko';
import nb from './lang/nb';
import pl from './lang/pl';
import pt from './lang/pt';
import ro from './lang/ro';
import ru from './lang/ru';
import sl from './lang/sl';
import sv from './lang/sv';
import th from './lang/th';
import tr from './lang/tr';
import zhhans from './lang/zh-hans';
import zhhant from './lang/zh-hant';

// The install wizard's words. {x} is filled in. The owner sees no ports, addresses or file
// names: this is simply the install. The log lines stay for a failure's reason.
const en = {
  title: 'Install SoundTap',
  askAddress: 'Which speaker?',
  askAddressText:
    'Enter the address of a speaker that still runs Bose’s software. Your router lists it.',
  address: 'Address',
  next: 'Next',
  thisSpeaker: 'This speaker',
  confirmTitle: 'Install SoundTap on this speaker?',
  confirmText: 'Note: SoundTap completely replaces Bose’s software on this speaker.',
  confirmChanges: 'What changes',
  confirmOverwrite: 'Bose’s software is overwritten.',
  confirmControl: 'From then on you control the speaker with SoundTap.',
  confirmBack: 'Want to go back to the original Bose software later? That is possible.',
  confirmBackLink: 'Read how on the SoundTap website',
  confirmCheck: 'I understand that SoundTap replaces Bose’s software on this speaker.',
  untestedNote: 'Not tested on this model yet',
  untestedText:
    'SoundTap has not been tested on this model yet. After the installation it asks whether sound and network work. Without an answer within 24 hours, or without a network in the first hour after switching on, the speaker goes back to Bose’s software by itself.',
  untestedStart: 'Install anyway',
  untestedSome: 'Not tested on every model yet',
  untestedModels:
    'If this is a SoundTouch 20 Series III or a SoundTouch 30: SoundTap has not been tested on it yet. After the installation it asks whether sound and network work. Without an answer within 24 hours, or without a network in the first hour after switching on, the speaker goes back to Bose’s software by itself.',
  untestedDone:
    'The speaker restarts. SoundTap then asks whether sound and network work. Without your answer the speaker goes back to Bose’s software.',
  start: 'Install SoundTap',
  runText: 'You do not need to do anything. Keep it plugged in. This takes a few minutes.',
  preparing: 'Preparing…',
  downloading: 'Downloading SoundTap…',
  installing: 'Installing SoundTap…',
  restarting: 'Restarting…',
  verifying: 'Checking SoundTap…',
  waitingBose: 'Waiting for Bose’s software…',
  whyRelease: 'SoundTap could not be checked. Is the internet working?',
  whyChanged: 'The speaker stopped answering before the install began. Search again.',
  whyNotBack: 'SoundTap did not answer after the restart. Search again.',
  whyNotYet:
    'The newest version of SoundTap does not support this model yet. Nothing was changed on the speaker. Try again once a newer version is out.',
  apEyebrow: '{name} · one more step',
  apTitle: 'Put the speaker in setup mode',
  apText: 'For this speaker, the install goes through its own Wi-Fi network.',
  apHold: 'Hold Preset 2 and Volume down together until the Wi-Fi light blinks orange.',
  apJoin: 'Join this phone to the speaker’s own network, Bose SoundTouch …, and come back.',
  apWaiting: 'Waiting for the speaker…',
  apNewEyebrow: 'Speaker not found',
  joinEyebrow: '{name} · SoundTap is installed',
  joinTitle: 'Connect to the speaker',
  joinText:
    'The speaker is not on your Wi-Fi yet. It now has a network of its own, through which you give it your Wi-Fi.',
  join1: 'Open this phone’s Wi-Fi settings.',
  join2: 'Choose the network that starts with SoundTap. No password is needed.',
  join3: 'Come back: here you then choose your own Wi-Fi for the speaker.',
  joinWaiting: 'Waiting until this phone is on the speaker’s network…',
  apNewText:
    'Is your speaker not on your Wi-Fi yet, for example because it is new or was reset? In setup mode it makes a network of its own. Through it SoundTap is put on, and then you choose your Wi-Fi.',
  apOpenWifi: 'Open Wi-Fi settings',
  doneTitle: 'SoundTap is installed!',
  doneText:
    'The speaker restarts. In a few moments you can control it in the SoundTap app or at soundtap.local in your browser.',
  openSpeaker: 'Open the speaker',
  stalled: 'Progress has stopped',
  checkHelp: 'Check progress without starting another installation.',
  checkStatus: 'Check status',
  failedTitle: 'That did not work',
  retry: 'Try again',
  cancel: 'Cancel',
  back: 'Back',
  logReach: 'Bose’s software at {ip}:8090',
  logNoReach: 'No answer on {ip}:8090',
  logSpeaker: '{name} ({type})',
  logClock: 'Waiting for the speaker’s clock (it needs the internet)…',
  logClockLate: 'The speaker’s clock is not set: it cannot download SoundTap itself.',
  logStart: 'Asked the speaker to install SoundTap',
  logRefused: 'The speaker did not take the request',
  logState: '{state} {percent}%',
  logStuck: 'Bose’s software stays idle: the install did not start.',
  logGone: 'Bose’s software stopped answering: restarting.',
  logUpload: 'Update page open at {ip}:17008',
  logRelease: 'Release {name}',
  logFetched: 'Downloaded {mb} MB',
  logSent: 'Sent to the speaker',
  logUploadFailed: 'The upload failed: {why}',
  logDone: 'SoundTap answers at {ip}',
  stIdle: 'waiting',
  stChecking: 'checking the update feed',
  stDownloading: 'downloading',
  stAuthenticating: 'checking the package',
  stInstalling: 'installing',
  stCompleted: 'finished',
  another: 'Install another speaker',
  apKeyPreset: 'Preset 2',
  apKeyVolume: 'Volume −',
  apSeeLight: 'Light blinks orange',
  apSeeDisplay: 'Setup mode on',
  apHoldFor: 'Hold Preset 2 and Volume − for 5 seconds.',
  apLight: 'The light blinks orange: the speaker makes its own Wi-Fi network.',
  apDisplay: 'The display says Setup mode on: the speaker makes its own Wi-Fi network.',
  joinNetwork: 'Choose the network {network}. No password is needed.',
};

export type InstallKey = keyof typeof en;

const nl: Record<InstallKey, string> = {
  title: 'SoundTap installeren',
  askAddress: 'Welke speaker?',
  askAddressText:
    'Vul het adres in van een speaker die nog Bose-software draait. Je router laat het zien.',
  address: 'Adres',
  next: 'Volgende',
  thisSpeaker: 'Deze speaker',
  confirmTitle: 'SoundTap op deze speaker installeren?',
  confirmText: 'Let op: SoundTap vervangt de Bose-software op deze speaker volledig.',
  confirmChanges: 'Wat er verandert',
  confirmOverwrite: 'De Bose-software wordt overschreven.',
  confirmControl: 'Je bedient de speaker voortaan met SoundTap.',
  confirmBack: 'Wil je later toch terug naar de originele Bose-software? Dat is mogelijk.',
  confirmBackLink: 'Lees hoe op de SoundTap-website',
  confirmCheck: 'Ik begrijp dat SoundTap de Bose-software op deze speaker vervangt.',
  untestedNote: 'Nog niet op dit model getest',
  untestedText:
    'SoundTap is nog niet op dit model getest. Na de installatie vraagt SoundTap of geluid en netwerk werken. Zonder antwoord binnen 24 uur, of zonder netwerk in het eerste uur na het aanzetten, gaat de speaker vanzelf terug naar de Bose-software.',
  untestedStart: 'Toch installeren',
  untestedSome: 'Nog niet op elk model getest',
  untestedModels:
    'Is dit een SoundTouch 20 Series III of een SoundTouch 30? Daarop is SoundTap nog niet getest. Na de installatie vraagt SoundTap dan of geluid en netwerk werken. Zonder antwoord binnen 24 uur, of zonder netwerk in het eerste uur na het aanzetten, gaat de speaker vanzelf terug naar de Bose-software.',
  untestedDone:
    'De speaker start opnieuw. Daarna vraagt SoundTap of geluid en netwerk werken. Zonder je antwoord gaat de speaker terug naar de Bose-software.',
  start: 'SoundTap installeren',
  runText: 'Je hoeft niets te doen. Laat de stekker erin. Dit duurt een paar minuten.',
  preparing: 'Voorbereiden…',
  downloading: 'SoundTap downloaden…',
  installing: 'SoundTap installeren…',
  restarting: 'Opnieuw opstarten…',
  verifying: 'SoundTap controleren…',
  waitingBose: 'Wachten op de Bose-software…',
  whyRelease: 'SoundTap kon niet worden gecontroleerd. Werkt het internet?',
  whyChanged: 'De speaker antwoordde niet meer voordat de installatie begon. Zoek opnieuw.',
  whyNotBack: 'SoundTap antwoordde niet na de herstart. Zoek opnieuw.',
  whyNotYet:
    'De nieuwste versie van SoundTap ondersteunt dit model nog niet. Er is niets veranderd op de speaker. Probeer het opnieuw als er een nieuwere versie is.',
  apEyebrow: '{name} · nog één stap',
  apTitle: 'Zet de speaker in instelmodus',
  apText: 'Bij deze speaker gaat het installeren via zijn eigen wifi-netwerk.',
  apHold: 'Houd preset 2 en volume omlaag samen vast tot het wifi-lampje oranje knippert.',
  apJoin:
    'Verbind deze telefoon met het eigen netwerk van de speaker, Bose SoundTouch …, en kom terug.',
  apWaiting: 'Wachten op de speaker…',
  apNewEyebrow: 'Speaker niet gevonden',
  joinEyebrow: '{name} · SoundTap is geïnstalleerd',
  joinTitle: 'Verbind met de speaker',
  joinText:
    'De speaker zit nog niet op je wifi. Hij heeft nu een eigen netwerk, waarmee je hem je wifi geeft.',
  join1: 'Open de wifi-instellingen van deze telefoon.',
  join2: 'Kies het netwerk dat begint met SoundTap. Er is geen wachtwoord nodig.',
  join3: 'Kom terug: hier kies je daarna je eigen wifi voor de speaker.',
  joinWaiting: 'Wachten tot deze telefoon op het netwerk van de speaker zit…',
  apNewText:
    'Zit je speaker nog niet op je wifi, bijvoorbeeld omdat hij nieuw of gereset is? In instelmodus maakt hij zijn eigen netwerk. Daarmee zetten we SoundTap erop, en daarna kies je je wifi.',
  apOpenWifi: 'Wifi-instellingen openen',
  doneTitle: 'SoundTap is geïnstalleerd!',
  doneText:
    'De speaker start opnieuw. Over enkele ogenblikken bedien je hem in de SoundTap-app of via soundtap.local in je browser.',
  openSpeaker: 'Naar de speaker',
  stalled: 'Geen voortgang meer',
  checkHelp: 'Controleer de voortgang zonder opnieuw te installeren.',
  checkStatus: 'Status controleren',
  failedTitle: 'Dat lukte niet',
  retry: 'Opnieuw proberen',
  cancel: 'Annuleren',
  back: 'Terug',
  logReach: 'Bose-software op {ip}:8090',
  logNoReach: 'Geen antwoord op {ip}:8090',
  logSpeaker: '{name} ({type})',
  logClock: 'Wachten op de klok van de speaker (die heeft internet nodig)…',
  logClockLate: 'De klok van de speaker staat niet goed: hij kan SoundTap niet zelf downloaden.',
  logStart: 'Speaker gevraagd SoundTap te installeren',
  logRefused: 'De speaker nam het verzoek niet aan',
  logState: '{state} {percent}%',
  logStuck: 'Bose-software blijft stil: de installatie begon niet.',
  logGone: 'Bose-software antwoordt niet meer: herstarten.',
  logUpload: 'Updatepagina open op {ip}:17008',
  logRelease: 'Release {name}',
  logFetched: '{mb} MB gedownload',
  logSent: 'Naar de speaker verstuurd',
  logUploadFailed: 'Versturen mislukt: {why}',
  logDone: 'SoundTap antwoordt op {ip}',
  stIdle: 'wachten',
  stChecking: 'updatefeed controleren',
  stDownloading: 'downloaden',
  stAuthenticating: 'pakket controleren',
  stInstalling: 'installeren',
  stCompleted: 'klaar',
  another: 'Nog een speaker installeren',
  apKeyPreset: 'Preset 2',
  apKeyVolume: 'Volume −',
  apSeeLight: 'Lampje knippert oranje',
  apSeeDisplay: 'Instelmodus aan',
  apHoldFor: 'Houd Preset 2 en Volume − 5 seconden vast.',
  apLight: 'Het lampje knippert oranje: de speaker maakt zijn eigen wifi-netwerk.',
  apDisplay: 'Op het schermpje staat Instelmodus aan: de speaker maakt zijn eigen wifi-netwerk.',
  joinNetwork: 'Kies het netwerk {network}. Er is geen wachtwoord nodig.',
};

// The other languages, one file each in lang/, in the app's languages (lib/i18n).
const all: Record<string, Record<InstallKey, string>> = {
  en,
  nl,
  af,
  cs,
  da,
  de,
  el,
  es,
  fi,
  fr,
  hu,
  it,
  ja,
  ko,
  nb,
  pl,
  pt,
  ro,
  ru,
  sl,
  sv,
  th,
  tr,
  'zh-hans': zhhans,
  'zh-hant': zhhant,
};

export type InstallT = (key: InstallKey, args?: Record<string, string | number>) => string;

export function installT(lang: string): InstallT {
  return (key, args = {}) =>
    (all[lang]?.[key] ?? en[key]).replace(/\{(?<k>\w+)\}/gu, (_m, k: string) =>
      String(args[k] ?? '')
    );
}
