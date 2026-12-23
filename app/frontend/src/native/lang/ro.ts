// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const ro: Record<AppKey, string> = {
  findingSpeakers: 'Se caută difuzoare',
  sameWifi: 'Difuzoarele din această rețea Wi-Fi apar aici de la sine.',
  noSpeakersFound:
    'Încă nu s-a găsit niciunul. Este acest telefon în aceeași rețea Wi-Fi ca difuzoarele dvs.?',
  noSpeakersFoundTV:
    'Încă nu s-a găsit niciunul. Este acest televizor în aceeași rețea Wi-Fi ca difuzoarele dvs.?',
  addByAddress: 'Introduceți adresa manual',
  addressTitle: 'Ce adresă are difuzorul dvs.?',
  addressText: 'Routerul o afișează la dispozitivele conectate.',
  back: 'Înapoi',
  connect: 'Conectați',
  notASpeaker: 'Niciun difuzor SoundTap nu răspunde la această adresă.',
  welcomeTitle: 'Difuzoarele dvs. SoundTouch, din nou ale dvs.',
  welcomeText:
    'SoundTap este un software nou pentru difuzoarele Bose SoundTouch. Ele continuă să funcționeze, și fără Bose.',
  welcomeMusic: 'Radio, Spotify și muzica dvs.',
  welcomeMusicText: 'Totul din această aplicație.',
  welcomeHome: 'Pur și simplu acasă',
  welcomeHomeText:
    'Aplicația comunică direct cu difuzoarele în propria dvs. rețea. Nu este nevoie de cont.',
  welcomeEach: 'Difuzor cu difuzor',
  welcomeEachText: 'Dvs. alegeți ce difuzoare primesc SoundTap.',
  next: 'Următorul',
  permTitle: 'Găsiți difuzoarele din rețeaua dvs.',
  permText:
    'Pentru a găsi difuzoarele, telefonul vă va cere imediat acces la dispozitivele din rețeaua locală. Alegeți Permiteți.',
  permTextTV:
    'Pentru a găsi difuzoarele, televizorul vă va cere imediat acces la dispozitivele din rețeaua locală. Alegeți Permiteți.',
  permNote: 'Aplicația caută doar difuzoare. Nimic nu iese din rețeaua dvs.',
  permGo: 'Continuați',
  deniedTitle: 'Fără acces, aplicația nu găsește difuzoare',
  deniedText:
    'Permiteți accesul SoundTap la rețeaua locală în setările telefonului, apoi reveniți.',
  deniedTextTV:
    'Permiteți accesul SoundTap la rețeaua locală în setările televizorului, apoi reveniți.',
  openSettings: 'Deschideți setările',
  yourSpeakers: 'Difuzoarele dvs.',
  searching: 'Se caută în rețeaua dvs. Wi-Fi…',
  withBose: 'Încă cu software-ul Bose',
  install: 'Instalați',
  boseOnlyNote:
    'Încă niciun difuzor cu SoundTap. Instalați SoundTap pe un difuzor pentru a începe.',
  notListed: 'Difuzorul dvs. nu apare în listă?',
  opensAtOnce:
    'Dacă aplicația găsește un difuzor cu SoundTap, îl deschide imediat. Difuzoarele cu software-ul Bose le puteți instala apoi din lista de difuzoare.',
  widget: 'Widget',
  widgetSpeaker: 'Pentru ce difuzor este acest widget?',
  widgetNoSpeaker: 'Deschideți SoundTap pentru a vă găsi difuzoarele',
};

export default ro;
