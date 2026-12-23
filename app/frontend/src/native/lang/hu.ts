// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const hu: Record<AppKey, string> = {
  findingSpeakers: 'Hangszórók keresése',
  sameWifi: 'Az ezen a Wi-Fi-hálózaton lévő hangszórók maguktól megjelennek itt.',
  noSpeakersFound:
    'Még nincs találat. Ez a telefon ugyanazon a Wi-Fi-hálózaton van, mint a hangszórói?',
  noSpeakersFoundTV:
    'Még nincs találat. Ez a tévé ugyanazon a Wi-Fi-hálózaton van, mint a hangszórói?',
  addByAddress: 'Cím megadása kézzel',
  addressTitle: 'Mi a hangszóró címe?',
  addressText: 'A routere a csatlakoztatott eszközöknél mutatja.',
  back: 'Vissza',
  connect: 'Csatlakozás',
  notASpeaker: 'Ezen a címen nem válaszol SoundTap hangszóró.',
  welcomeTitle: 'SoundTouch hangszórói újra az Önéi',
  welcomeText:
    'A SoundTap új szoftver a Bose SoundTouch hangszórókhoz. Tovább működnek, a Bose nélkül is.',
  welcomeMusic: 'Rádió, Spotify és a saját zenéje',
  welcomeMusicText: 'Mindez ebből az alkalmazásból.',
  welcomeHome: 'Egyszerűen otthon',
  welcomeHomeText:
    'Az alkalmazás közvetlenül a saját hálózatán kommunikál a hangszóróival. Nincs szükség fiókra.',
  welcomeEach: 'Hangszóróról hangszóróra',
  welcomeEachText: 'Ön dönti el, mely hangszórók kapják meg a SoundTapot.',
  next: 'Tovább',
  permTitle: 'Hangszórók megkeresése a hálózatán',
  permText:
    'A hangszórók megtalálásához a telefon most hozzáférést kér a helyi hálózatán lévő eszközökhöz. Ott válassza az Engedélyezés lehetőséget.',
  permTextTV:
    'A hangszórók megtalálásához a tévé most hozzáférést kér a helyi hálózatán lévő eszközökhöz. Ott válassza az Engedélyezés lehetőséget.',
  permNote: 'Az alkalmazás csak hangszórókat keres. Semmi nem hagyja el a hálózatát.',
  permGo: 'Folytatás',
  deniedTitle: 'Hozzáférés nélkül az alkalmazás nem talál hangszórókat',
  deniedText:
    'A telefon beállításaiban engedélyezze a SoundTap számára a Helyi hálózat hozzáférést, majd térjen vissza.',
  deniedTextTV:
    'A tévé beállításaiban engedélyezze a SoundTap számára a Helyi hálózat hozzáférést, majd térjen vissza.',
  openSettings: 'Beállítások megnyitása',
  yourSpeakers: 'Az Ön hangszórói',
  searching: 'Keresés a Wi-Fi-hálózatán…',
  withBose: 'Még a Bose szoftverével',
  install: 'Telepítés',
  boseOnlyNote:
    'Még egyik hangszórón sincs SoundTap. A kezdéshez telepítse a SoundTapot egy hangszóróra.',
  notListed: 'Nem látja a hangszóróját?',
  opensAtOnce:
    'Ha az alkalmazás SoundTap hangszórót talál, azonnal megnyitja. A Bose szoftverét futtató hangszórókra ezután a hangszórólistából telepítheti.',
  widget: 'Widget',
  widgetSpeaker: 'Melyik hangszóróhoz tartozik ez a widget?',
  widgetNoSpeaker: 'Nyissa meg a SoundTapet a hangszórói kereséséhez',
};

export default hu;
