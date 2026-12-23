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
import { isTV } from '../ui/tv';

// What only the app says: the web page is served by a speaker and never has to find one.
// English is the fallback for a language without its own line yet.
export const appEn = {
  findingSpeakers: 'Looking for speakers',
  sameWifi: 'Speakers on this Wi-Fi network show up here by themselves.',
  noSpeakersFound: 'None found yet. Is this phone on the same Wi-Fi network as your speakers?',
  noSpeakersFoundTV: 'None found yet. Is this TV on the same Wi-Fi network as your speakers?',
  addByAddress: 'Enter the address yourself',
  addressTitle: 'What is your speaker’s address?',
  addressText: 'Your router shows it with the connected devices.',
  back: 'Back',
  connect: 'Connect',
  notASpeaker: 'No SoundTap speaker responds at this address.',
  welcomeTitle: 'Your SoundTouch speakers, yours again',
  welcomeText:
    'SoundTap is new software for Bose SoundTouch speakers. They keep working, also without Bose.',
  welcomeMusic: 'Radio, Spotify and your own music',
  welcomeMusicText: 'All from this app.',
  welcomeHome: 'Simply at home',
  welcomeHomeText:
    'The app talks to your speakers directly on your own network. No account needed.',
  welcomeEach: 'Speaker by speaker',
  welcomeEachText: 'You choose which speakers get SoundTap.',
  next: 'Next',
  permTitle: 'Find speakers on your network',
  permText:
    'To find your speakers, your phone asks next for access to devices on your local network. Choose Allow there.',
  permTextTV:
    'To find your speakers, your TV asks next for access to devices on your local network. Choose Allow there.',
  permNote: 'The app only looks for speakers. Nothing leaves your network.',
  permGo: 'Continue',
  deniedTitle: 'Without access the app finds no speakers',
  deniedText: 'Allow SoundTap access to the local network in your phone’s settings, and come back.',
  deniedTextTV: 'Allow SoundTap access to the local network in your TV’s settings, and come back.',
  openSettings: 'Open settings',
  yourSpeakers: 'Your speakers',
  searching: 'Searching your Wi-Fi network…',
  withBose: 'Still with Bose’s software',
  install: 'Install',
  boseOnlyNote: 'No speaker with SoundTap yet. Install SoundTap on a speaker to begin.',
  notListed: 'Is your speaker not listed?',
  opensAtOnce:
    'If the app finds a speaker with SoundTap, it opens it at once. Speakers with Bose’s software you can then install from the speaker list.',
  widget: 'Widget',
  widgetSpeaker: 'Which speaker is this widget for?',
  widgetNoSpeaker: 'Open SoundTap to find your speakers',
};

export type AppKey = keyof typeof appEn;

const nl: Record<AppKey, string> = {
  findingSpeakers: 'Speakers zoeken',
  sameWifi: 'Speakers op dit wifi-netwerk verschijnen hier vanzelf.',
  noSpeakersFound:
    'Nog niets gevonden. Zit deze telefoon op hetzelfde wifi-netwerk als je speakers?',
  noSpeakersFoundTV: 'Nog niets gevonden. Zit deze tv op hetzelfde wifi-netwerk als je speakers?',
  addByAddress: 'Adres zelf invullen',
  addressTitle: 'Welk adres heeft je speaker?',
  addressText: 'Je router laat het zien bij de aangesloten apparaten.',
  back: 'Terug',
  connect: 'Verbinden',
  notASpeaker: 'Op dit adres antwoordt geen SoundTap-speaker.',
  welcomeTitle: 'Je SoundTouch-speakers, weer van jou',
  welcomeText:
    'SoundTap is nieuwe software voor Bose SoundTouch-speakers. Ze blijven werken, ook zonder Bose.',
  welcomeMusic: 'Radio, Spotify en je eigen muziek',
  welcomeMusicText: 'Alles vanuit deze app.',
  welcomeHome: 'Gewoon thuis',
  welcomeHomeText:
    'De app praat rechtstreeks met je speakers in je eigen netwerk. Geen account nodig.',
  welcomeEach: 'Per speaker',
  welcomeEachText: 'Je kiest zelf op welke speakers SoundTap komt.',
  next: 'Verder',
  permTitle: 'Speakers in je netwerk vinden',
  permText:
    'Om je speakers te vinden, vraagt je telefoon zo om toestemming voor apparaten in je lokale netwerk. Kies daar Toestaan.',
  permTextTV:
    'Om je speakers te vinden, vraagt je tv zo om toestemming voor apparaten in je lokale netwerk. Kies daar Toestaan.',
  permNote: 'De app kijkt alleen naar speakers. Er gaat niets naar buiten.',
  permGo: 'Doorgaan',
  deniedTitle: 'Zonder toestemming vindt de app geen speakers',
  deniedText:
    'Zet in de instellingen van je telefoon Lokaal netwerk aan voor SoundTap en kom terug.',
  deniedTextTV: 'Zet in de instellingen van je tv Lokaal netwerk aan voor SoundTap en kom terug.',
  openSettings: 'Naar instellingen',
  yourSpeakers: 'Je speakers',
  searching: 'Zoeken op je wifi-netwerk…',
  withBose: 'Nog met Bose-software',
  install: 'Installeren',
  boseOnlyNote: 'Nog geen speaker met SoundTap. Installeer SoundTap op een speaker om te beginnen.',
  notListed: 'Staat je speaker er niet bij?',
  opensAtOnce:
    'Vindt de app een speaker met SoundTap, dan opent hij die meteen. Speakers met Bose-software kun je daarna vanuit de speakerlijst installeren.',
  widget: 'Widget',
  widgetSpeaker: 'Voor welke speaker is deze widget?',
  widgetNoSpeaker: 'Open SoundTap om je speakers te vinden',
};

// The other languages, one file each in lang/, as the app's own (lib/i18n).
const messages: Record<string, Partial<Record<AppKey, string>>> = {
  en: appEn,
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

// A TV says so where a phone would: its own line for a key that has one (…TV).
const isKey = (key: string): key is AppKey => key in appEn;
const onTV = (key: AppKey): AppKey => {
  const tv = `${key}TV`;
  return isTV() && isKey(tv) ? tv : key;
};

export function appT(lang: string): (key: AppKey) => string {
  return (given) => {
    const key = onTV(given);
    return messages[lang]?.[key] ?? appEn[key];
  };
}
