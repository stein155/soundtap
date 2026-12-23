// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const fr: Record<AppKey, string> = {
  findingSpeakers: 'Recherche des enceintes',
  sameWifi: 'Les enceintes de ce réseau Wi-Fi apparaissent ici d’elles-mêmes.',
  noSpeakersFound:
    'Rien trouvé pour l’instant. Ce téléphone est-il sur le même réseau Wi-Fi que vos enceintes ?',
  noSpeakersFoundTV:
    'Rien trouvé pour l’instant. Ce téléviseur est-il sur le même réseau Wi-Fi que vos enceintes ?',
  addByAddress: 'Saisir l’adresse vous-même',
  addressTitle: 'Quelle est l’adresse de votre enceinte ?',
  addressText: 'Votre routeur l’indique avec les appareils connectés.',
  back: 'Retour',
  connect: 'Se connecter',
  notASpeaker: 'Aucune enceinte SoundTap ne répond à cette adresse.',
  welcomeTitle: 'Vos enceintes SoundTouch, de nouveau à vous',
  welcomeText:
    'SoundTap est un nouveau logiciel pour les enceintes Bose SoundTouch. Elles continuent de fonctionner, même sans Bose.',
  welcomeMusic: 'Radio, Spotify et votre propre musique',
  welcomeMusicText: 'Le tout depuis cette app.',
  welcomeHome: 'Tout simplement chez vous',
  welcomeHomeText:
    'L’app parle directement à vos enceintes sur votre propre réseau. Aucun compte nécessaire.',
  welcomeEach: 'Enceinte par enceinte',
  welcomeEachText: 'Vous choisissez quelles enceintes reçoivent SoundTap.',
  next: 'Suivant',
  permTitle: 'Trouver les enceintes sur votre réseau',
  permText:
    'Pour trouver vos enceintes, votre téléphone va demander l’accès aux appareils de votre réseau local. Choisissez alors Autoriser.',
  permTextTV:
    'Pour trouver vos enceintes, votre téléviseur va demander l’accès aux appareils de votre réseau local. Choisissez alors Autoriser.',
  permNote: 'L’app ne cherche que des enceintes. Rien ne quitte votre réseau.',
  permGo: 'Continuer',
  deniedTitle: 'Sans accès, l’app ne trouve aucune enceinte',
  deniedText:
    'Dans les paramètres de votre téléphone, autorisez Réseau local pour SoundTap, puis revenez.',
  deniedTextTV:
    'Dans les paramètres de votre téléviseur, autorisez Réseau local pour SoundTap, puis revenez.',
  openSettings: 'Ouvrir les paramètres',
  yourSpeakers: 'Vos enceintes',
  searching: 'Recherche sur votre réseau Wi-Fi…',
  withBose: 'Encore avec le logiciel Bose',
  install: 'Installer',
  boseOnlyNote:
    'Aucune enceinte avec SoundTap pour l’instant. Installez SoundTap sur une enceinte pour commencer.',
  notListed: 'Votre enceinte n’apparaît pas ?',
  opensAtOnce:
    'Si l’app trouve une enceinte avec SoundTap, elle l’ouvre aussitôt. Vous pourrez ensuite installer les enceintes avec le logiciel Bose depuis la liste des enceintes.',
  widget: 'Widget',
  widgetSpeaker: 'Pour quelle enceinte est ce widget ?',
  widgetNoSpeaker: 'Ouvrez SoundTap pour trouver vos enceintes',
};

export default fr;
