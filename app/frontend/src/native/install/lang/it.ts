// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { InstallKey } from '../messages';

const it: Record<InstallKey, string> = {
  title: 'Installa SoundTap',
  askAddress: 'Quale diffusore?',
  askAddressText:
    'Inserisci l’indirizzo di un diffusore che usa ancora il software Bose. Lo trovi nel router.',
  address: 'Indirizzo',
  next: 'Avanti',
  thisSpeaker: 'Questo diffusore',
  confirmTitle: 'Installare SoundTap su questo diffusore?',
  confirmText:
    'Attenzione: SoundTap sostituisce completamente il software Bose su questo diffusore.',
  confirmChanges: 'Cosa cambia',
  confirmOverwrite: 'Il software Bose viene sovrascritto.',
  confirmControl: 'Da quel momento controlli il diffusore con SoundTap.',
  confirmBack: 'Vuoi tornare in seguito al software Bose originale? È possibile.',
  confirmBackLink: 'Scopri come sul sito di SoundTap',
  confirmCheck: 'Ho capito che SoundTap sostituisce il software Bose su questo diffusore.',
  untestedNote: 'Non ancora provato su questo modello',
  untestedText:
    'SoundTap non è ancora stato provato su questo modello. Dopo l’installazione ti chiede se audio e rete funzionano. Senza risposta entro 24 ore, o senza rete nella prima ora dopo l’accensione, il diffusore torna da solo al software Bose.',
  untestedStart: 'Installa comunque',
  untestedSome: 'Non ancora provato su tutti i modelli',
  untestedModels:
    'Se questo è un SoundTouch 20 Series III o un SoundTouch 30, SoundTap non è ancora stato provato su questo modello. Dopo l’installazione ti chiede se audio e rete funzionano. Senza risposta entro 24 ore, o senza rete nella prima ora dopo l’accensione, il diffusore torna da solo al software Bose.',
  untestedDone:
    'Il diffusore si riavvia. Poi SoundTap ti chiede se audio e rete funzionano. Senza la tua risposta il diffusore torna al software Bose.',
  start: 'Installa SoundTap',
  runText:
    'Non devi fare nulla. Lascia il diffusore collegato alla corrente. Ci vorranno alcuni minuti.',
  preparing: 'Preparazione…',
  downloading: 'Download di SoundTap…',
  installing: 'Installazione di SoundTap…',
  restarting: 'Riavvio…',
  verifying: 'Verifica di SoundTap…',
  waitingBose: 'In attesa del software Bose…',
  whyRelease: 'Impossibile verificare SoundTap. Internet funziona?',
  whyChanged:
    'Il diffusore ha smesso di rispondere prima dell’inizio dell’installazione. Cerca di nuovo.',
  whyNotBack: 'SoundTap non ha risposto dopo il riavvio. Cerca di nuovo.',
  whyNotYet:
    'La versione più recente di SoundTap non supporta ancora questo modello. Sul diffusore non è cambiato nulla. Riprova quando uscirà una versione più recente.',
  apEyebrow: '{name} · ancora un passaggio',
  apTitle: 'Metti il diffusore in modalità di configurazione',
  apText: 'Per questo diffusore l’installazione passa dalla sua rete Wi-Fi.',
  apHold:
    'Tieni premuti insieme Preset 2 e Volume − finché la spia Wi-Fi non lampeggia in arancione.',
  apJoin: 'Collega questo telefono alla rete del diffusore, Bose SoundTouch …, poi torna qui.',
  apWaiting: 'In attesa del diffusore…',
  apNewEyebrow: 'Diffusore non trovato',
  joinEyebrow: '{name} · SoundTap è installato',
  joinTitle: 'Collegati al diffusore',
  joinText:
    'Il diffusore non è ancora sul tuo Wi-Fi. Ora ha una rete sua, tramite la quale gli dai il tuo Wi-Fi.',
  join1: 'Apri le impostazioni Wi-Fi di questo telefono.',
  join2: 'Scegli la rete che inizia con SoundTap. Non serve una password.',
  join3: 'Torna qui: poi sceglierai il tuo Wi-Fi per il diffusore.',
  joinWaiting: 'In attesa che questo telefono sia sulla rete del diffusore…',
  apNewText:
    'Il tuo diffusore non è ancora sul tuo Wi-Fi, per esempio perché è nuovo o è stato ripristinato? In modalità di configurazione crea una rete sua. Tramite quella si installa SoundTap, poi scegli il tuo Wi-Fi.',
  apOpenWifi: 'Apri le impostazioni Wi-Fi',
  doneTitle: 'SoundTap è installato!',
  doneText:
    'Il diffusore si riavvia. Tra pochi istanti potrai controllarlo nell’app SoundTap o su soundtap.local nel tuo browser.',
  openSpeaker: 'Apri il diffusore',
  stalled: 'L’installazione non avanza',
  checkHelp: 'Controlla i progressi senza avviare un’altra installazione.',
  checkStatus: 'Controlla stato',
  failedTitle: 'Non ha funzionato',
  retry: 'Riprova',
  cancel: 'Annulla',
  back: 'Indietro',
  logReach: 'Software Bose su {ip}:8090',
  logNoReach: 'Nessuna risposta da {ip}:8090',
  logSpeaker: '{name} ({type})',
  logClock: 'In attesa dell’orologio del diffusore (serve internet)…',
  logClockLate: 'L’orologio del diffusore non è impostato: non può scaricare SoundTap da solo.',
  logStart: 'Chiesto al diffusore di installare SoundTap',
  logRefused: 'Il diffusore non ha accettato la richiesta',
  logState: '{state} {percent}%',
  logStuck: 'Il software Bose resta inattivo: l’installazione non è partita.',
  logGone: 'Il software Bose non risponde più: riavvio.',
  logUpload: 'Pagina di aggiornamento aperta su {ip}:17008',
  logRelease: 'Versione {name}',
  logFetched: 'Scaricati {mb} MB',
  logSent: 'Inviato al diffusore',
  logUploadFailed: 'Invio non riuscito: {why}',
  logDone: 'SoundTap risponde su {ip}',
  stIdle: 'in attesa',
  stChecking: 'controllo del feed degli aggiornamenti',
  stDownloading: 'download',
  stAuthenticating: 'verifica del pacchetto',
  stInstalling: 'installazione',
  stCompleted: 'completato',
  another: 'Installa su un altro diffusore',
  apKeyPreset: 'Preset 2',
  apKeyVolume: 'Volume −',
  apSeeLight: 'La spia lampeggia in arancione',
  apSeeDisplay: 'Modalità configurazione attiva',
  apHoldFor: 'Tieni premuti Preset 2 e Volume − per 5 secondi.',
  apLight: 'La spia lampeggia in arancione: il diffusore crea la sua rete Wi-Fi.',
  apDisplay:
    'Il display mostra Modalità configurazione attiva: il diffusore crea la sua rete Wi-Fi.',
  joinNetwork: 'Scegli la rete {network}. Non serve una password.',
};

export default it;
