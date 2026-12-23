// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const pt: Record<AppKey, string> = {
  findingSpeakers: 'Procurando alto-falantes',
  sameWifi: 'Os alto-falantes desta rede Wi-Fi aparecem aqui automaticamente.',
  noSpeakersFound:
    'Nenhum encontrado ainda. Este celular está na mesma rede Wi-Fi que seus alto-falantes?',
  noSpeakersFoundTV:
    'Nenhum encontrado ainda. Esta TV está na mesma rede Wi-Fi que seus alto-falantes?',
  addByAddress: 'Digitar o endereço',
  addressTitle: 'Qual é o endereço do seu alto-falante?',
  addressText: 'Seu roteador mostra esse endereço junto com os dispositivos conectados.',
  back: 'Voltar',
  connect: 'Conectar',
  notASpeaker: 'Nenhum alto-falante SoundTap responde neste endereço.',
  welcomeTitle: 'Seus alto-falantes SoundTouch, seus de novo',
  welcomeText:
    'O SoundTap é um novo software para alto-falantes Bose SoundTouch. Eles continuam funcionando, mesmo sem a Bose.',
  welcomeMusic: 'Rádio, Spotify e suas próprias músicas',
  welcomeMusicText: 'Tudo neste app.',
  welcomeHome: 'Simplesmente em casa',
  welcomeHomeText:
    'O app fala direto com seus alto-falantes na sua própria rede. Não precisa de conta.',
  welcomeEach: 'Alto-falante por alto-falante',
  welcomeEachText: 'Você escolhe quais alto-falantes recebem o SoundTap.',
  next: 'Avançar',
  permTitle: 'Encontrar alto-falantes na sua rede',
  permText:
    'Para encontrar seus alto-falantes, o celular vai pedir acesso aos dispositivos da sua rede local. Escolha Permitir.',
  permTextTV:
    'Para encontrar seus alto-falantes, a TV vai pedir acesso aos dispositivos da sua rede local. Escolha Permitir.',
  permNote: 'O app só procura alto-falantes. Nada sai da sua rede.',
  permGo: 'Continuar',
  deniedTitle: 'Sem acesso, o app não encontra alto-falantes',
  deniedText:
    'Permita que o SoundTap acesse a rede local nas configurações do celular e volte aqui.',
  deniedTextTV: 'Permita que o SoundTap acesse a rede local nas configurações da TV e volte aqui.',
  openSettings: 'Abrir configurações',
  yourSpeakers: 'Seus alto-falantes',
  searching: 'Procurando na sua rede Wi-Fi…',
  withBose: 'Ainda com o software da Bose',
  install: 'Instalar',
  boseOnlyNote:
    'Nenhum alto-falante com SoundTap ainda. Instale o SoundTap em um alto-falante para começar.',
  notListed: 'Seu alto-falante não aparece?',
  opensAtOnce:
    'Se o app encontrar um alto-falante com SoundTap, ele o abre na hora. Os alto-falantes com o software da Bose você pode instalar depois pela lista de alto-falantes.',
  widget: 'Widget',
  widgetSpeaker: 'Para qual alto-falante é este widget?',
  widgetNoSpeaker: 'Abra o SoundTap para encontrar seus alto-falantes',
};

export default pt;
