// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const cs: Record<AppKey, string> = {
  findingSpeakers: 'Hledání reproduktorů',
  sameWifi: 'Reproduktory v této síti Wi-Fi se tu zobrazí samy.',
  noSpeakersFound:
    'Zatím nic nenalezeno. Je tento telefon ve stejné síti Wi-Fi jako vaše reproduktory?',
  noSpeakersFoundTV:
    'Zatím nic nenalezeno. Je tato televize ve stejné síti Wi-Fi jako vaše reproduktory?',
  addByAddress: 'Zadat adresu ručně',
  addressTitle: 'Jakou adresu má váš reproduktor?',
  addressText: 'Najdete ji v routeru mezi připojenými zařízeními.',
  back: 'Zpět',
  connect: 'Připojit',
  notASpeaker: 'Na této adrese neodpovídá žádný reproduktor SoundTap.',
  welcomeTitle: 'Vaše reproduktory SoundTouch opět patří vám',
  welcomeText:
    'SoundTap je nový software pro reproduktory Bose SoundTouch. Fungují dál, i bez Bose.',
  welcomeMusic: 'Rádio, Spotify a vaše vlastní hudba',
  welcomeMusicText: 'Vše z této aplikace.',
  welcomeHome: 'Prostě doma',
  welcomeHomeText:
    'Aplikace komunikuje s reproduktory přímo ve vaší vlastní síti. Účet není potřeba.',
  welcomeEach: 'Reproduktor po reproduktoru',
  welcomeEachText: 'Sami si vyberete, které reproduktory dostanou SoundTap.',
  next: 'Další',
  permTitle: 'Najít reproduktory ve vaší síti',
  permText:
    'Aby aplikace našla vaše reproduktory, telefon vás teď požádá o přístup k zařízením v místní síti. Zvolte tam Povolit.',
  permTextTV:
    'Aby aplikace našla vaše reproduktory, televize vás teď požádá o přístup k zařízením v místní síti. Zvolte tam Povolit.',
  permNote: 'Aplikace hledá jen reproduktory. Nic neopouští vaši síť.',
  permGo: 'Pokračovat',
  deniedTitle: 'Bez přístupu aplikace žádné reproduktory nenajde',
  deniedText: 'V nastavení telefonu povolte pro SoundTap oprávnění Místní síť a vraťte se.',
  deniedTextTV: 'V nastavení televize povolte pro SoundTap oprávnění Místní síť a vraťte se.',
  openSettings: 'Otevřít nastavení',
  yourSpeakers: 'Vaše reproduktory',
  searching: 'Hledání ve vaší síti Wi-Fi…',
  withBose: 'Stále se softwarem Bose',
  install: 'Nainstalovat',
  boseOnlyNote: 'Zatím žádný reproduktor se SoundTap. Začněte instalací SoundTap na reproduktor.',
  notListed: 'Váš reproduktor tu není?',
  opensAtOnce:
    'Pokud aplikace najde reproduktor se SoundTap, hned ho otevře. Reproduktory se softwarem Bose pak můžete nainstalovat ze seznamu reproduktorů.',
  widget: 'Widget',
  widgetSpeaker: 'Pro který reproduktor je tento widget?',
  widgetNoSpeaker: 'Otevřete SoundTap a najděte své reproduktory',
};

export default cs;
