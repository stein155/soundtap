// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const nb: Record<AppKey, string> = {
  findingSpeakers: 'Leter etter høyttalere',
  sameWifi: 'Høyttalere på dette Wi-Fi-nettverket dukker opp her av seg selv.',
  noSpeakersFound:
    'Ingen funnet ennå. Er denne telefonen på samme Wi-Fi-nettverk som høyttalerne dine?',
  noSpeakersFoundTV:
    'Ingen funnet ennå. Er denne TV-en på samme Wi-Fi-nettverk som høyttalerne dine?',
  addByAddress: 'Skriv inn adressen selv',
  addressTitle: 'Hvilken adresse har høyttaleren din?',
  addressText: 'Ruteren din viser den blant de tilkoblede enhetene.',
  back: 'Tilbake',
  connect: 'Koble til',
  notASpeaker: 'Ingen SoundTap-høyttaler svarer på denne adressen.',
  welcomeTitle: 'SoundTouch-høyttalerne dine, dine igjen',
  welcomeText:
    'SoundTap er ny programvare for Bose SoundTouch-høyttalere. De fortsetter å virke, også uten Bose.',
  welcomeMusic: 'Radio, Spotify og din egen musikk',
  welcomeMusicText: 'Alt fra denne appen.',
  welcomeHome: 'Rett og slett hjemme',
  welcomeHomeText:
    'Appen snakker direkte med høyttalerne dine i ditt eget nettverk. Ingen konto nødvendig.',
  welcomeEach: 'Høyttaler for høyttaler',
  welcomeEachText: 'Du velger selv hvilke høyttalere som får SoundTap.',
  next: 'Neste',
  permTitle: 'Finn høyttalere i nettverket ditt',
  permText:
    'For å finne høyttalerne dine ber telefonen straks om tilgang til enheter i det lokale nettverket. Velg Tillat der.',
  permTextTV:
    'For å finne høyttalerne dine ber TV-en straks om tilgang til enheter i det lokale nettverket. Velg Tillat der.',
  permNote: 'Appen ser bare etter høyttalere. Ingenting forlater nettverket ditt.',
  permGo: 'Fortsett',
  deniedTitle: 'Uten tilgang finner appen ingen høyttalere',
  deniedText:
    'Gi SoundTap tilgang til lokalt nettverk i innstillingene på telefonen, og kom tilbake.',
  deniedTextTV:
    'Gi SoundTap tilgang til lokalt nettverk i innstillingene på TV-en, og kom tilbake.',
  openSettings: 'Åpne innstillinger',
  yourSpeakers: 'Høyttalerne dine',
  searching: 'Søker i Wi-Fi-nettverket ditt…',
  withBose: 'Fortsatt med Boses programvare',
  install: 'Installer',
  boseOnlyNote:
    'Ingen høyttaler med SoundTap ennå. Installer SoundTap på en høyttaler for å begynne.',
  notListed: 'Står ikke høyttaleren din på listen?',
  opensAtOnce:
    'Finner appen en høyttaler med SoundTap, åpner den høyttaleren med en gang. Høyttalere med Boses programvare kan du deretter installere fra høyttalerlisten.',
  widget: 'Widget',
  widgetSpeaker: 'Hvilken høyttaler er denne widgeten for?',
  widgetNoSpeaker: 'Åpne SoundTap for å finne høyttalerne dine',
};

export default nb;
