// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const sv: Record<AppKey, string> = {
  findingSpeakers: 'Letar efter högtalare',
  sameWifi: 'Högtalare på det här Wi-Fi-nätverket dyker upp här av sig själva.',
  noSpeakersFound:
    'Inga hittade ännu. Är den här telefonen på samma Wi-Fi-nätverk som dina högtalare?',
  noSpeakersFoundTV:
    'Inga hittade ännu. Är den här tv:n på samma Wi-Fi-nätverk som dina högtalare?',
  addByAddress: 'Ange adressen själv',
  addressTitle: 'Vilken adress har din högtalare?',
  addressText: 'Din router visar den bland de anslutna enheterna.',
  back: 'Tillbaka',
  connect: 'Anslut',
  notASpeaker: 'Ingen SoundTap-högtalare svarar på den här adressen.',
  welcomeTitle: 'Dina SoundTouch-högtalare, dina igen',
  welcomeText:
    'SoundTap är ny programvara för Bose SoundTouch-högtalare. De fortsätter att fungera, även utan Bose.',
  welcomeMusic: 'Radio, Spotify och din egen musik',
  welcomeMusicText: 'Allt från den här appen.',
  welcomeHome: 'Helt enkelt hemma',
  welcomeHomeText:
    'Appen pratar direkt med dina högtalare i ditt eget nätverk. Inget konto behövs.',
  welcomeEach: 'Högtalare för högtalare',
  welcomeEachText: 'Du väljer själv vilka högtalare som får SoundTap.',
  next: 'Nästa',
  permTitle: 'Hitta högtalare i ditt nätverk',
  permText:
    'För att hitta dina högtalare ber telefonen strax om åtkomst till enheter i ditt lokala nätverk. Välj Tillåt där.',
  permTextTV:
    'För att hitta dina högtalare ber tv:n strax om åtkomst till enheter i ditt lokala nätverk. Välj Tillåt där.',
  permNote: 'Appen letar bara efter högtalare. Ingenting lämnar ditt nätverk.',
  permGo: 'Fortsätt',
  deniedTitle: 'Utan åtkomst hittar appen inga högtalare',
  deniedText:
    'Ge SoundTap åtkomst till lokalt nätverk i telefonens inställningar och kom tillbaka.',
  deniedTextTV: 'Ge SoundTap åtkomst till lokalt nätverk i tv:ns inställningar och kom tillbaka.',
  openSettings: 'Öppna inställningar',
  yourSpeakers: 'Dina högtalare',
  searching: 'Söker i ditt Wi-Fi-nätverk…',
  withBose: 'Fortfarande med Boses programvara',
  install: 'Installera',
  boseOnlyNote:
    'Ingen högtalare med SoundTap ännu. Installera SoundTap på en högtalare för att börja.',
  notListed: 'Saknas din högtalare i listan?',
  opensAtOnce:
    'Hittar appen en högtalare med SoundTap öppnas den direkt. Högtalare med Boses programvara kan du sedan installera från högtalarlistan.',
  widget: 'Widget',
  widgetSpeaker: 'Vilken högtalare är den här widgeten för?',
  widgetNoSpeaker: 'Öppna SoundTap för att hitta dina högtalare',
};

export default sv;
