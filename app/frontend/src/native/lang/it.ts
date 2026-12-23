// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const it: Record<AppKey, string> = {
  findingSpeakers: 'Ricerca dei diffusori',
  sameWifi: 'I diffusori su questa rete Wi-Fi compaiono qui da soli.',
  noSpeakersFound:
    'Ancora nessuno trovato. Questo telefono è sulla stessa rete Wi-Fi dei tuoi diffusori?',
  noSpeakersFoundTV:
    'Ancora nessuno trovato. Questo televisore è sulla stessa rete Wi-Fi dei tuoi diffusori?',
  addByAddress: 'Inserisci l’indirizzo a mano',
  addressTitle: 'Qual è l’indirizzo del tuo diffusore?',
  addressText: 'Il router lo mostra tra i dispositivi connessi.',
  back: 'Indietro',
  connect: 'Connetti',
  notASpeaker: 'Nessun diffusore SoundTap risponde a questo indirizzo.',
  welcomeTitle: 'I tuoi diffusori SoundTouch, di nuovo tuoi',
  welcomeText:
    'SoundTap è un nuovo software per i diffusori Bose SoundTouch. Continuano a funzionare, anche senza Bose.',
  welcomeMusic: 'Radio, Spotify e la tua musica',
  welcomeMusicText: 'Tutto da questa app.',
  welcomeHome: 'Semplicemente a casa',
  welcomeHomeText:
    'L’app parla direttamente con i tuoi diffusori sulla tua rete. Nessun account necessario.',
  welcomeEach: 'Un diffusore alla volta',
  welcomeEachText: 'Scegli tu quali diffusori ricevono SoundTap.',
  next: 'Avanti',
  permTitle: 'Trova i diffusori sulla tua rete',
  permText:
    'Per trovare i tuoi diffusori, il telefono ti chiederà l’accesso ai dispositivi della rete locale. Lì scegli Consenti.',
  permTextTV:
    'Per trovare i tuoi diffusori, il televisore ti chiederà l’accesso ai dispositivi della rete locale. Lì scegli Consenti.',
  permNote: 'L’app cerca solo diffusori. Nulla esce dalla tua rete.',
  permGo: 'Continua',
  deniedTitle: 'Senza accesso l’app non trova diffusori',
  deniedText:
    'Nelle impostazioni del telefono consenti a SoundTap l’accesso a Rete locale, poi torna qui.',
  deniedTextTV:
    'Nelle impostazioni del televisore consenti a SoundTap l’accesso a Rete locale, poi torna qui.',
  openSettings: 'Apri le impostazioni',
  yourSpeakers: 'I tuoi diffusori',
  searching: 'Ricerca sulla tua rete Wi-Fi…',
  withBose: 'Ancora con il software Bose',
  install: 'Installa',
  boseOnlyNote:
    'Ancora nessun diffusore con SoundTap. Installa SoundTap su un diffusore per iniziare.',
  notListed: 'Il tuo diffusore non è nell’elenco?',
  opensAtOnce:
    'Se l’app trova un diffusore con SoundTap, lo apre subito. I diffusori con il software Bose potrai poi installarli dall’elenco dei diffusori.',
  widget: 'Widget',
  widgetSpeaker: 'Per quale diffusore è questo widget?',
  widgetNoSpeaker: 'Apri SoundTap per trovare i tuoi diffusori',
};

export default it;
