// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const pl: Record<AppKey, string> = {
  findingSpeakers: 'Szukanie głośników',
  sameWifi: 'Głośniki w tej sieci Wi-Fi pojawią się tutaj same.',
  noSpeakersFound:
    'Jeszcze nic nie znaleziono. Czy ten telefon jest w tej samej sieci Wi-Fi co Twoje głośniki?',
  noSpeakersFoundTV:
    'Jeszcze nic nie znaleziono. Czy ten telewizor jest w tej samej sieci Wi-Fi co Twoje głośniki?',
  addByAddress: 'Wpisz adres samodzielnie',
  addressTitle: 'Jaki adres ma Twój głośnik?',
  addressText: 'Router pokazuje go na liście podłączonych urządzeń.',
  back: 'Wstecz',
  connect: 'Połącz',
  notASpeaker: 'Pod tym adresem nie odpowiada żaden głośnik SoundTap.',
  welcomeTitle: 'Twoje głośniki SoundTouch znów należą do Ciebie',
  welcomeText:
    'SoundTap to nowe oprogramowanie dla głośników Bose SoundTouch. Działają dalej, także bez Bose.',
  welcomeMusic: 'Radio, Spotify i Twoja własna muzyka',
  welcomeMusicText: 'Wszystko w tej aplikacji.',
  welcomeHome: 'Po prostu w domu',
  welcomeHomeText:
    'Aplikacja łączy się z głośnikami bezpośrednio w Twojej własnej sieci. Konto nie jest potrzebne.',
  welcomeEach: 'Głośnik po głośniku',
  welcomeEachText: 'Sam wybierasz, które głośniki dostaną SoundTap.',
  next: 'Dalej',
  permTitle: 'Znajdź głośniki w swojej sieci',
  permText:
    'Aby znaleźć głośniki, telefon zaraz poprosi o dostęp do urządzeń w sieci lokalnej. Wybierz tam Zezwól.',
  permTextTV:
    'Aby znaleźć głośniki, telewizor zaraz poprosi o dostęp do urządzeń w sieci lokalnej. Wybierz tam Zezwól.',
  permNote: 'Aplikacja szuka tylko głośników. Nic nie wychodzi poza Twoją sieć.',
  permGo: 'Kontynuuj',
  deniedTitle: 'Bez dostępu aplikacja nie znajdzie głośników',
  deniedText: 'Zezwól SoundTap na dostęp do sieci lokalnej w ustawieniach telefonu i wróć tutaj.',
  deniedTextTV:
    'Zezwól SoundTap na dostęp do sieci lokalnej w ustawieniach telewizora i wróć tutaj.',
  openSettings: 'Otwórz ustawienia',
  yourSpeakers: 'Twoje głośniki',
  searching: 'Szukanie w Twojej sieci Wi-Fi…',
  withBose: 'Wciąż z oprogramowaniem Bose',
  install: 'Zainstaluj',
  boseOnlyNote: 'Nie ma jeszcze głośnika z SoundTap. Zainstaluj SoundTap na głośniku, aby zacząć.',
  notListed: 'Nie widzisz swojego głośnika?',
  opensAtOnce:
    'Jeśli aplikacja znajdzie głośnik z SoundTap, od razu go otworzy. Głośniki z oprogramowaniem Bose możesz potem zainstalować z listy głośników.',
  widget: 'Widżet',
  widgetSpeaker: 'Do którego głośnika jest ten widżet?',
  widgetNoSpeaker: 'Otwórz SoundTap, aby znaleźć swoje głośniki',
};

export default pl;
