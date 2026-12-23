// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const fi: Record<AppKey, string> = {
  findingSpeakers: 'Etsitään kaiuttimia',
  sameWifi: 'Tämän Wi-Fi-verkon kaiuttimet tulevat tähän näkyviin itsestään.',
  noSpeakersFound:
    'Mitään ei ole vielä löytynyt. Onko tämä puhelin samassa Wi-Fi-verkossa kuin kaiuttimesi?',
  noSpeakersFoundTV:
    'Mitään ei ole vielä löytynyt. Onko tämä televisio samassa Wi-Fi-verkossa kuin kaiuttimesi?',
  addByAddress: 'Anna osoite itse',
  addressTitle: 'Mikä on kaiuttimesi osoite?',
  addressText: 'Reitittimesi näyttää sen yhdistettyjen laitteiden kohdalla.',
  back: 'Takaisin',
  connect: 'Yhdistä',
  notASpeaker: 'Tässä osoitteessa ei vastaa yksikään SoundTap-kaiutin.',
  welcomeTitle: 'SoundTouch-kaiuttimesi, taas sinun',
  welcomeText:
    'SoundTap on uusi ohjelmisto Bose SoundTouch -kaiuttimille. Ne toimivat edelleen, myös ilman Bosea.',
  welcomeMusic: 'Radio, Spotify ja oma musiikkisi',
  welcomeMusicText: 'Kaikki tästä sovelluksesta.',
  welcomeHome: 'Yksinkertaisesti kotona',
  welcomeHomeText: 'Sovellus puhuu kaiuttimillesi suoraan omassa verkossasi. Tiliä ei tarvita.',
  welcomeEach: 'Kaiutin kerrallaan',
  welcomeEachText: 'Sinä valitset, mitkä kaiuttimet saavat SoundTapin.',
  next: 'Seuraava',
  permTitle: 'Etsi kaiuttimet verkostasi',
  permText:
    'Jotta kaiuttimesi löytyvät, puhelin pyytää seuraavaksi pääsyä lähiverkkosi laitteisiin. Valitse siinä Salli.',
  permTextTV:
    'Jotta kaiuttimesi löytyvät, televisio pyytää seuraavaksi pääsyä lähiverkkosi laitteisiin. Valitse siinä Salli.',
  permNote: 'Sovellus etsii vain kaiuttimia. Mitään ei lähde verkostasi.',
  permGo: 'Jatka',
  deniedTitle: 'Ilman käyttöoikeutta sovellus ei löydä kaiuttimia',
  deniedText:
    'Salli SoundTapille Lähiverkko-käyttöoikeus puhelimen asetuksissa ja palaa sitten takaisin.',
  deniedTextTV:
    'Salli SoundTapille Lähiverkko-käyttöoikeus television asetuksissa ja palaa sitten takaisin.',
  openSettings: 'Avaa asetukset',
  yourSpeakers: 'Kaiuttimesi',
  searching: 'Etsitään Wi-Fi-verkostasi…',
  withBose: 'Vielä Bosen ohjelmistolla',
  install: 'Asenna',
  boseOnlyNote:
    'Yhdessäkään kaiuttimessa ei ole vielä SoundTapia. Aloita asentamalla SoundTap kaiuttimeen.',
  notListed: 'Eikö kaiutintasi ole listalla?',
  opensAtOnce:
    'Jos sovellus löytää kaiuttimen, jossa on SoundTap, se avaa sen heti. Kaiuttimiin, joissa on Bosen ohjelmisto, voit sen jälkeen asentaa SoundTapin kaiutinluettelosta.',
  widget: 'Widget',
  widgetSpeaker: 'Mille kaiuttimelle tämä widget on?',
  widgetNoSpeaker: 'Avaa SoundTap ja etsi kaiuttimesi',
};

export default fi;
