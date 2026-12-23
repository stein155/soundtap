// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const da: Record<AppKey, string> = {
  findingSpeakers: 'Søger efter højttalere',
  sameWifi: 'Højttalere på dette Wi-Fi-netværk dukker selv op her.',
  noSpeakersFound:
    'Ingen fundet endnu. Er denne telefon på samme Wi-Fi-netværk som dine højttalere?',
  noSpeakersFoundTV: 'Ingen fundet endnu. Er dette tv på samme Wi-Fi-netværk som dine højttalere?',
  addByAddress: 'Indtast adressen selv',
  addressTitle: 'Hvad er din højttalers adresse?',
  addressText: 'Din router viser den sammen med de tilsluttede enheder.',
  back: 'Tilbage',
  connect: 'Tilslut',
  notASpeaker: 'Ingen SoundTap-højttaler svarer på denne adresse.',
  welcomeTitle: 'Dine SoundTouch-højttalere, dine igen',
  welcomeText:
    'SoundTap er ny software til Bose SoundTouch-højttalere. De bliver ved med at virke, også uden Bose.',
  welcomeMusic: 'Radio, Spotify og din egen musik',
  welcomeMusicText: 'Alt sammen fra denne app.',
  welcomeHome: 'Helt enkelt derhjemme',
  welcomeHomeText:
    'Appen taler direkte med dine højttalere på dit eget netværk. Ingen konto nødvendig.',
  welcomeEach: 'Højttaler for højttaler',
  welcomeEachText: 'Du vælger selv, hvilke højttalere der får SoundTap.',
  next: 'Næste',
  permTitle: 'Find højttalere på dit netværk',
  permText:
    'For at finde dine højttalere beder din telefon nu om adgang til enheder på dit lokale netværk. Vælg Tillad.',
  permTextTV:
    'For at finde dine højttalere beder dit tv nu om adgang til enheder på dit lokale netværk. Vælg Tillad.',
  permNote: 'Appen leder kun efter højttalere. Intet forlader dit netværk.',
  permGo: 'Fortsæt',
  deniedTitle: 'Uden adgang finder appen ingen højttalere',
  deniedText:
    'Tillad SoundTap adgang til Lokalt netværk i telefonens indstillinger, og kom så tilbage.',
  deniedTextTV:
    'Tillad SoundTap adgang til Lokalt netværk i tv’ets indstillinger, og kom så tilbage.',
  openSettings: 'Åbn indstillinger',
  yourSpeakers: 'Dine højttalere',
  searching: 'Søger på dit Wi-Fi-netværk…',
  withBose: 'Stadig med Bose-software',
  install: 'Installer',
  boseOnlyNote:
    'Ingen højttaler med SoundTap endnu. Installer SoundTap på en højttaler for at komme i gang.',
  notListed: 'Står din højttaler ikke på listen?',
  opensAtOnce:
    'Finder appen en højttaler med SoundTap, åbner den den med det samme. Højttalere med Bose-software kan du derefter installere fra højttalerlisten.',
  widget: 'Widget',
  widgetSpeaker: 'Hvilken højttaler er denne widget til?',
  widgetNoSpeaker: 'Åbn SoundTap for at finde dine højttalere',
};

export default da;
