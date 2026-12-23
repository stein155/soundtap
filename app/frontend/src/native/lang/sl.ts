// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const sl: Record<AppKey, string> = {
  findingSpeakers: 'Iskanje zvočnikov',
  sameWifi: 'Zvočniki v tem omrežju Wi-Fi se tukaj prikažejo sami.',
  noSpeakersFound: 'Še nič ni najdeno. Ali je ta telefon v istem omrežju Wi-Fi kot vaši zvočniki?',
  noSpeakersFoundTV:
    'Še nič ni najdeno. Ali je ta televizor v istem omrežju Wi-Fi kot vaši zvočniki?',
  addByAddress: 'Sami vnesite naslov',
  addressTitle: 'Kakšen naslov ima vaš zvočnik?',
  addressText: 'Usmerjevalnik ga prikaže pri povezanih napravah.',
  back: 'Nazaj',
  connect: 'Poveži',
  notASpeaker: 'Na tem naslovu se ne odziva noben zvočnik SoundTap.',
  welcomeTitle: 'Vaši zvočniki SoundTouch, spet vaši',
  welcomeText:
    'SoundTap je nova programska oprema za zvočnike Bose SoundTouch. Delujejo naprej, tudi brez Bose.',
  welcomeMusic: 'Radio, Spotify in vaša lastna glasba',
  welcomeMusicText: 'Vse iz te aplikacije.',
  welcomeHome: 'Preprosto doma',
  welcomeHomeText:
    'Aplikacija se z zvočniki pogovarja neposredno v vašem lastnem omrežju. Račun ni potreben.',
  welcomeEach: 'Zvočnik za zvočnikom',
  welcomeEachText: 'Sami izberete, kateri zvočniki dobijo SoundTap.',
  next: 'Naprej',
  permTitle: 'Poiščite zvočnike v svojem omrežju',
  permText:
    'Da najde vaše zvočnike, bo telefon zdaj zaprosil za dostop do naprav v lokalnem omrežju. Tam izberite Dovoli.',
  permTextTV:
    'Da najde vaše zvočnike, bo televizor zdaj zaprosil za dostop do naprav v lokalnem omrežju. Tam izberite Dovoli.',
  permNote: 'Aplikacija išče samo zvočnike. Nič ne zapusti vašega omrežja.',
  permGo: 'Nadaljuj',
  deniedTitle: 'Brez dostopa aplikacija ne najde zvočnikov',
  deniedText: 'V nastavitvah telefona dovolite SoundTapu dostop do lokalnega omrežja in se vrnite.',
  deniedTextTV:
    'V nastavitvah televizorja dovolite SoundTapu dostop do lokalnega omrežja in se vrnite.',
  openSettings: 'Odpri nastavitve',
  yourSpeakers: 'Vaši zvočniki',
  searching: 'Iskanje v vašem omrežju Wi-Fi…',
  withBose: 'Še s programsko opremo Bose',
  install: 'Namesti',
  boseOnlyNote: 'Še noben zvočnik nima SoundTapa. Za začetek namestite SoundTap na zvočnik.',
  notListed: 'Vašega zvočnika ni na seznamu?',
  opensAtOnce:
    'Če aplikacija najde zvočnik s SoundTapom, ga takoj odpre. Zvočnike s programsko opremo Bose lahko nato namestite s seznama zvočnikov.',
  widget: 'Pripomoček',
  widgetSpeaker: 'Za kateri zvočnik je ta pripomoček?',
  widgetNoSpeaker: 'Odprite SoundTap in poiščite svoje zvočnike',
};

export default sl;
