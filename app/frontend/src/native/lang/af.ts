// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const af: Record<AppKey, string> = {
  findingSpeakers: 'Soek luidsprekers',
  sameWifi: 'Luidsprekers op hierdie Wi-Fi-netwerk verskyn vanself hier.',
  noSpeakersFound:
    'Nog niks gevind nie. Is hierdie foon op dieselfde Wi-Fi-netwerk as jou luidsprekers?',
  noSpeakersFoundTV:
    'Nog niks gevind nie. Is hierdie TV op dieselfde Wi-Fi-netwerk as jou luidsprekers?',
  addByAddress: 'Voer self die adres in',
  addressTitle: 'Wat is jou luidspreker se adres?',
  addressText: 'Jou router wys dit by die gekoppelde toestelle.',
  back: 'Terug',
  connect: 'Verbind',
  notASpeaker: 'Geen SoundTap-luidspreker antwoord by hierdie adres nie.',
  welcomeTitle: 'Jou SoundTouch-luidsprekers, weer joune',
  welcomeText:
    'SoundTap is nuwe sagteware vir Bose SoundTouch-luidsprekers. Hulle hou aan werk, ook sonder Bose.',
  welcomeMusic: 'Radio, Spotify en jou eie musiek',
  welcomeMusicText: 'Alles vanuit hierdie toep.',
  welcomeHome: 'Eenvoudig tuis',
  welcomeHomeText:
    'Die toep praat direk met jou luidsprekers op jou eie netwerk. Geen rekening nodig nie.',
  welcomeEach: 'Luidspreker vir luidspreker',
  welcomeEachText: 'Jy kies self watter luidsprekers SoundTap kry.',
  next: 'Volgende',
  permTitle: 'Vind luidsprekers op jou netwerk',
  permText:
    'Om jou luidsprekers te vind, vra jou foon nou toegang tot toestelle op jou plaaslike netwerk. Kies daar Laat toe.',
  permTextTV:
    'Om jou luidsprekers te vind, vra jou TV nou toegang tot toestelle op jou plaaslike netwerk. Kies daar Laat toe.',
  permNote: 'Die toep soek net na luidsprekers. Niks verlaat jou netwerk nie.',
  permGo: 'Gaan voort',
  deniedTitle: 'Sonder toegang vind die toep geen luidsprekers nie',
  deniedText:
    'Stel Plaaslike netwerk vir SoundTap op Laat toe in jou foon se instellings, en kom dan terug.',
  deniedTextTV:
    'Stel Plaaslike netwerk vir SoundTap op Laat toe in jou TV se instellings, en kom dan terug.',
  openSettings: 'Maak instellings oop',
  yourSpeakers: 'Jou luidsprekers',
  searching: 'Soek op jou Wi-Fi-netwerk…',
  withBose: 'Nog met Bose-sagteware',
  install: 'Installeer',
  boseOnlyNote:
    'Nog geen luidspreker met SoundTap nie. Installeer SoundTap op ’n luidspreker om te begin.',
  notListed: 'Is jou luidspreker nie gelys nie?',
  opensAtOnce:
    'As die toep ’n luidspreker met SoundTap vind, maak dit dit dadelik oop. Luidsprekers met Bose-sagteware kan jy daarna van die luidsprekerlys af installeer.',
  widget: 'Legstuk',
  widgetSpeaker: 'Vir watter luidspreker is hierdie legstuk?',
  widgetNoSpeaker: 'Maak SoundTap oop om jou luidsprekers te vind',
};

export default af;
