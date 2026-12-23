// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const es: Record<AppKey, string> = {
  findingSpeakers: 'Buscando altavoces',
  sameWifi: 'Los altavoces de esta red Wi-Fi aparecen aquí solos.',
  noSpeakersFound:
    'Aún no se ha encontrado ninguno. ¿Está este teléfono en la misma red Wi-Fi que tus altavoces?',
  noSpeakersFoundTV:
    'Aún no se ha encontrado ninguno. ¿Está esta televisión en la misma red Wi-Fi que tus altavoces?',
  addByAddress: 'Introducir la dirección a mano',
  addressTitle: '¿Cuál es la dirección de tu altavoz?',
  addressText: 'Tu router la muestra entre los dispositivos conectados.',
  back: 'Atrás',
  connect: 'Conectar',
  notASpeaker: 'Ningún altavoz SoundTap responde en esta dirección.',
  welcomeTitle: 'Tus altavoces SoundTouch, otra vez tuyos',
  welcomeText:
    'SoundTap es un software nuevo para altavoces Bose SoundTouch. Siguen funcionando, también sin Bose.',
  welcomeMusic: 'Radio, Spotify y tu propia música',
  welcomeMusicText: 'Todo desde esta app.',
  welcomeHome: 'Sencillamente en casa',
  welcomeHomeText:
    'La app habla directamente con tus altavoces en tu propia red. Sin necesidad de cuenta.',
  welcomeEach: 'Altavoz a altavoz',
  welcomeEachText: 'Tú eliges qué altavoces reciben SoundTap.',
  next: 'Siguiente',
  permTitle: 'Encontrar altavoces en tu red',
  permText:
    'Para encontrar tus altavoces, el teléfono te pedirá ahora acceso a los dispositivos de tu red local. Elige Permitir.',
  permTextTV:
    'Para encontrar tus altavoces, la televisión te pedirá ahora acceso a los dispositivos de tu red local. Elige Permitir.',
  permNote: 'La app solo busca altavoces. Nada sale de tu red.',
  permGo: 'Continuar',
  deniedTitle: 'Sin acceso, la app no encuentra altavoces',
  deniedText:
    'En los ajustes del teléfono, permite a SoundTap el acceso a Red local y vuelve aquí.',
  deniedTextTV:
    'En los ajustes de la televisión, permite a SoundTap el acceso a Red local y vuelve aquí.',
  openSettings: 'Abrir ajustes',
  yourSpeakers: 'Tus altavoces',
  searching: 'Buscando en tu red Wi-Fi…',
  withBose: 'Aún con el software de Bose',
  install: 'Instalar',
  boseOnlyNote:
    'Aún no hay ningún altavoz con SoundTap. Instala SoundTap en un altavoz para empezar.',
  notListed: '¿No aparece tu altavoz?',
  opensAtOnce:
    'Si la app encuentra un altavoz con SoundTap, lo abre enseguida. Los altavoces con el software de Bose puedes instalarlos después desde la lista de altavoces.',
  widget: 'Widget',
  widgetSpeaker: '¿Para qué altavoz es este widget?',
  widgetNoSpeaker: 'Abre SoundTap para encontrar tus altavoces',
};

export default es;
