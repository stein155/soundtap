// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const de: Record<AppKey, string> = {
  findingSpeakers: 'Lautsprecher werden gesucht',
  sameWifi: 'Lautsprecher in diesem WLAN erscheinen hier von selbst.',
  noSpeakersFound:
    'Noch nichts gefunden. Ist dieses Smartphone im selben WLAN wie Ihre Lautsprecher?',
  noSpeakersFoundTV:
    'Noch nichts gefunden. Ist dieser Fernseher im selben WLAN wie Ihre Lautsprecher?',
  addByAddress: 'Adresse selbst eingeben',
  addressTitle: 'Welche Adresse hat Ihr Lautsprecher?',
  addressText: 'Ihr Router zeigt sie bei den verbundenen Geräten an.',
  back: 'Zurück',
  connect: 'Verbinden',
  notASpeaker: 'Unter dieser Adresse antwortet kein SoundTap-Lautsprecher.',
  welcomeTitle: 'Ihre SoundTouch-Lautsprecher, wieder ganz Ihre',
  welcomeText:
    'SoundTap ist neue Software für Bose SoundTouch-Lautsprecher. Sie funktionieren weiter, auch ohne Bose.',
  welcomeMusic: 'Radio, Spotify und Ihre eigene Musik',
  welcomeMusicText: 'Alles aus dieser App.',
  welcomeHome: 'Einfach zu Hause',
  welcomeHomeText:
    'Die App spricht direkt mit Ihren Lautsprechern in Ihrem eigenen Netzwerk. Kein Konto nötig.',
  welcomeEach: 'Lautsprecher für Lautsprecher',
  welcomeEachText: 'Sie entscheiden, welche Lautsprecher SoundTap bekommen.',
  next: 'Weiter',
  permTitle: 'Lautsprecher in Ihrem Netzwerk finden',
  permText:
    'Damit die App Ihre Lautsprecher findet, fragt Ihr Smartphone gleich nach Zugriff auf Geräte in Ihrem lokalen Netzwerk. Wählen Sie dort Zulassen.',
  permTextTV:
    'Damit die App Ihre Lautsprecher findet, fragt Ihr Fernseher gleich nach Zugriff auf Geräte in Ihrem lokalen Netzwerk. Wählen Sie dort Zulassen.',
  permNote: 'Die App sucht nur nach Lautsprechern. Nichts verlässt Ihr Netzwerk.',
  permGo: 'Fortfahren',
  deniedTitle: 'Ohne Zugriff findet die App keine Lautsprecher',
  deniedText:
    'Stellen Sie in den Einstellungen Ihres Smartphones Lokales Netzwerk für SoundTap auf Zulassen und kehren Sie dann zurück.',
  deniedTextTV:
    'Stellen Sie in den Einstellungen Ihres Fernsehers Lokales Netzwerk für SoundTap auf Zulassen und kehren Sie dann zurück.',
  openSettings: 'Einstellungen öffnen',
  yourSpeakers: 'Ihre Lautsprecher',
  searching: 'Ihr WLAN wird durchsucht…',
  withBose: 'Noch mit Bose-Software',
  install: 'Installieren',
  boseOnlyNote:
    'Noch kein Lautsprecher mit SoundTap. Installieren Sie SoundTap auf einem Lautsprecher, um zu beginnen.',
  notListed: 'Fehlt Ihr Lautsprecher?',
  opensAtOnce:
    'Findet die App einen Lautsprecher mit SoundTap, öffnet sie ihn sofort. Lautsprecher mit Bose-Software können Sie danach aus der Lautsprecherliste installieren.',
  widget: 'Widget',
  widgetSpeaker: 'Für welchen Lautsprecher ist dieses Widget?',
  widgetNoSpeaker: 'Öffnen Sie SoundTap, um Ihre Lautsprecher zu finden',
};

export default de;
