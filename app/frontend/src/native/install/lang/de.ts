// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { InstallKey } from '../messages';

const de: Record<InstallKey, string> = {
  title: 'SoundTap installieren',
  askAddress: 'Welcher Lautsprecher?',
  askAddressText:
    'Geben Sie die Adresse eines Lautsprechers ein, auf dem noch die Bose-Software läuft. Ihr Router zeigt sie an.',
  address: 'Adresse',
  next: 'Weiter',
  thisSpeaker: 'Dieser Lautsprecher',
  confirmTitle: 'SoundTap auf diesem Lautsprecher installieren?',
  confirmText: 'Achtung: SoundTap ersetzt die Bose-Software auf diesem Lautsprecher vollständig.',
  confirmChanges: 'Was sich ändert',
  confirmOverwrite: 'Die Bose-Software wird überschrieben.',
  confirmControl: 'Danach steuern Sie den Lautsprecher mit SoundTap.',
  confirmBack: 'Möchten Sie später doch zur originalen Bose-Software zurück? Das ist möglich.',
  confirmBackLink: 'Wie das geht, lesen Sie auf der SoundTap-Website',
  confirmCheck: 'Ich verstehe, dass SoundTap die Bose-Software auf diesem Lautsprecher ersetzt.',
  untestedNote: 'Auf diesem Modell noch nicht getestet',
  untestedText:
    'SoundTap wurde auf diesem Modell noch nicht getestet. Nach der Installation fragt SoundTap, ob Ton und Netzwerk funktionieren. Ohne Antwort innerhalb von 24 Stunden oder ohne Netzwerk in der ersten Stunde nach dem Einschalten kehrt der Lautsprecher von selbst zur Bose-Software zurück.',
  untestedStart: 'Trotzdem installieren',
  untestedSome: 'Noch nicht auf jedem Modell getestet',
  untestedModels:
    'Ist das ein SoundTouch 20 Series III oder ein SoundTouch 30? Darauf wurde SoundTap noch nicht getestet. SoundTap fragt dann nach der Installation, ob Ton und Netzwerk funktionieren. Ohne Antwort innerhalb von 24 Stunden oder ohne Netzwerk in der ersten Stunde nach dem Einschalten kehrt der Lautsprecher von selbst zur Bose-Software zurück.',
  untestedDone:
    'Der Lautsprecher startet neu. Danach fragt SoundTap, ob Ton und Netzwerk funktionieren. Ohne Ihre Antwort kehrt der Lautsprecher zur Bose-Software zurück.',
  start: 'SoundTap installieren',
  runText:
    'Sie müssen nichts tun. Lassen Sie den Lautsprecher am Strom. Das dauert ein paar Minuten.',
  preparing: 'Wird vorbereitet…',
  downloading: 'SoundTap wird heruntergeladen…',
  installing: 'SoundTap wird installiert…',
  restarting: 'Neustart…',
  verifying: 'SoundTap wird geprüft…',
  waitingBose: 'Warten auf die Bose-Software…',
  whyRelease: 'SoundTap konnte nicht geprüft werden. Funktioniert das Internet?',
  whyChanged:
    'Der Lautsprecher hat nicht mehr geantwortet, bevor die Installation begann. Suchen Sie erneut.',
  whyNotBack: 'SoundTap hat nach dem Neustart nicht geantwortet. Suchen Sie erneut.',
  whyNotYet:
    'Die neueste Version von SoundTap unterstützt dieses Modell noch nicht. Am Lautsprecher wurde nichts geändert. Versuchen Sie es erneut, sobald es eine neuere Version gibt.',
  apEyebrow: '{name} · noch ein Schritt',
  apTitle: 'Lautsprecher in den Einrichtungsmodus versetzen',
  apText: 'Bei diesem Lautsprecher läuft die Installation über sein eigenes WLAN-Netzwerk.',
  apHold:
    'Halten Sie Preset 2 und Lautstärke − gleichzeitig gedrückt, bis die WLAN-Anzeige orange blinkt.',
  apJoin:
    'Verbinden Sie dieses Smartphone mit dem eigenen Netzwerk des Lautsprechers, Bose SoundTouch …, und kehren Sie dann hierher zurück.',
  apWaiting: 'Warten auf den Lautsprecher…',
  apNewEyebrow: 'Lautsprecher nicht gefunden',
  joinEyebrow: '{name} · SoundTap ist installiert',
  joinTitle: 'Mit dem Lautsprecher verbinden',
  joinText:
    'Der Lautsprecher ist noch nicht in Ihrem WLAN. Er hat jetzt ein eigenes Netzwerk, über das Sie ihm Ihr WLAN mitteilen.',
  join1: 'Öffnen Sie die WLAN-Einstellungen dieses Smartphones.',
  join2: 'Wählen Sie das Netzwerk, das mit SoundTap beginnt. Ein Passwort ist nicht nötig.',
  join3: 'Kehren Sie zurück: Hier wählen Sie dann Ihr eigenes WLAN für den Lautsprecher.',
  joinWaiting: 'Warten, bis dieses Smartphone im Netzwerk des Lautsprechers ist…',
  apNewText:
    'Ist Ihr Lautsprecher noch nicht in Ihrem WLAN, etwa weil er neu ist oder zurückgesetzt wurde? Im Einrichtungsmodus baut er ein eigenes Netzwerk auf. Darüber kommt SoundTap auf den Lautsprecher, und danach wählen Sie Ihr WLAN.',
  apOpenWifi: 'WLAN-Einstellungen öffnen',
  doneTitle: 'SoundTap ist installiert!',
  doneText:
    'Der Lautsprecher startet neu. In wenigen Augenblicken steuern Sie ihn in der SoundTap-App oder über soundtap.local in Ihrem Browser.',
  openSpeaker: 'Zum Lautsprecher',
  stalled: 'Kein Fortschritt mehr',
  checkHelp: 'Prüfe den Fortschritt, ohne eine neue Installation zu starten.',
  checkStatus: 'Status prüfen',
  failedTitle: 'Das hat nicht geklappt',
  retry: 'Erneut versuchen',
  cancel: 'Abbrechen',
  back: 'Zurück',
  logReach: 'Bose-Software unter {ip}:8090',
  logNoReach: 'Keine Antwort unter {ip}:8090',
  logSpeaker: '{name} ({type})',
  logClock: 'Warten auf die Uhr des Lautsprechers (sie braucht das Internet)…',
  logClockLate:
    'Die Uhr des Lautsprechers ist nicht gestellt: Er kann SoundTap nicht selbst herunterladen.',
  logStart: 'Lautsprecher aufgefordert, SoundTap zu installieren',
  logRefused: 'Der Lautsprecher hat die Anfrage nicht angenommen',
  logState: '{state} {percent}%',
  logStuck: 'Die Bose-Software bleibt untätig: Die Installation hat nicht begonnen.',
  logGone: 'Die Bose-Software antwortet nicht mehr: Neustart.',
  logUpload: 'Update-Seite offen unter {ip}:17008',
  logRelease: 'Release {name}',
  logFetched: '{mb} MB heruntergeladen',
  logSent: 'An den Lautsprecher gesendet',
  logUploadFailed: 'Hochladen fehlgeschlagen: {why}',
  logDone: 'SoundTap antwortet unter {ip}',
  stIdle: 'wartet',
  stChecking: 'prüft den Update-Feed',
  stDownloading: 'lädt herunter',
  stAuthenticating: 'prüft das Paket',
  stInstalling: 'installiert',
  stCompleted: 'fertig',
  another: 'Weiteren Lautsprecher installieren',
  apKeyPreset: 'Preset 2',
  apKeyVolume: 'Lautstärke −',
  apSeeLight: 'Anzeige blinkt orange',
  apSeeDisplay: 'Einrichtungsmodus an',
  apHoldFor: 'Halten Sie Preset 2 und Lautstärke − 5 Sekunden lang gedrückt.',
  apLight: 'Die Anzeige blinkt orange: Der Lautsprecher baut sein eigenes WLAN-Netzwerk auf.',
  apDisplay:
    'Im Display steht Einrichtungsmodus an: Der Lautsprecher baut sein eigenes WLAN-Netzwerk auf.',
  joinNetwork: 'Wählen Sie das Netzwerk {network}. Ein Passwort ist nicht nötig.',
};

export default de;
