// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { InstallKey } from '../messages';

const pt: Record<InstallKey, string> = {
  title: 'Instalar o SoundTap',
  askAddress: 'Qual alto-falante?',
  askAddressText:
    'Digite o endereço de um alto-falante que ainda usa o software da Bose. Seu roteador mostra esse endereço.',
  address: 'Endereço',
  next: 'Avançar',
  thisSpeaker: 'Este alto-falante',
  confirmTitle: 'Instalar o SoundTap neste alto-falante?',
  confirmText: 'Atenção: o SoundTap substitui completamente o software da Bose neste alto-falante.',
  confirmChanges: 'O que muda',
  confirmOverwrite: 'O software da Bose é sobrescrito.',
  confirmControl: 'A partir daí, você controla o alto-falante com o SoundTap.',
  confirmBack: 'Quer voltar depois ao software original da Bose? É possível.',
  confirmBackLink: 'Veja como no site do SoundTap',
  confirmCheck: 'Entendo que o SoundTap substitui o software da Bose neste alto-falante.',
  untestedNote: 'Ainda não testado neste modelo',
  untestedText:
    'O SoundTap ainda não foi testado neste modelo. Depois da instalação, ele pergunta se o som e o Wi-Fi funcionam. Sem resposta em 24 horas, ou após uma hora sem rede, o alto-falante volta sozinho para o software da Bose.',
  untestedStart: 'Instalar mesmo assim',
  untestedModels:
    'O SoundTap ainda não foi testado no SoundTouch 30 nem no SoundTouch 20 Series III. Neles, ele pergunta depois se o som e o Wi-Fi funcionam. Sem resposta em 24 horas, ou após uma hora sem rede, o alto-falante volta sozinho para o software da Bose.',
  untestedDone:
    'O alto-falante está reiniciando. Em seguida, o SoundTap pergunta se o som e o Wi-Fi funcionam. Sem a sua resposta, o alto-falante volta para o software da Bose.',
  start: 'Instalar o SoundTap',
  runText: 'Você não precisa fazer nada. Mantenha-o na tomada. Isso leva alguns minutos.',
  preparing: 'Preparando…',
  downloading: 'Baixando o SoundTap…',
  installing: 'Instalando o SoundTap…',
  restarting: 'Reiniciando…',
  verifying: 'Verificando o SoundTap…',
  waitingBose: 'Aguardando o software da Bose…',
  whyRelease: 'Não foi possível verificar o SoundTap. A internet está funcionando?',
  whyChanged:
    'O alto-falante parou de responder antes de a instalação começar. Pesquise novamente.',
  whyNotBack: 'O SoundTap não respondeu depois da reinicialização. Pesquise novamente.',
  whyNotYet:
    'A versão mais recente do SoundTap ainda não é compatível com este modelo. Nada foi alterado no alto-falante. Tente novamente quando sair uma versão mais nova.',
  apEyebrow: '{name} · só mais um passo',
  apTitle: 'Coloque o alto-falante no modo de configuração',
  apText: 'Neste alto-falante, a instalação é feita pela rede Wi-Fi própria dele.',
  apHold:
    'Mantenha pressionados a predefinição 2 e o botão de diminuir o volume ao mesmo tempo até a luz do Wi-Fi piscar em laranja.',
  apJoin: 'Conecte este celular à rede própria do alto-falante, Bose SoundTouch …, e volte aqui.',
  apWaiting: 'Aguardando o alto-falante…',
  apNewEyebrow: 'Alto-falante não encontrado',
  joinEyebrow: '{name} · SoundTap instalado',
  joinTitle: 'Conecte-se ao alto-falante',
  joinText:
    'O alto-falante ainda não está no seu Wi-Fi. Agora ele tem uma rede própria, pela qual você passa o seu Wi-Fi para ele.',
  join1: 'Abra as configurações de Wi-Fi deste celular.',
  join2: 'Escolha a rede que começa com SoundTap. Não é preciso senha.',
  join3: 'Volte aqui: depois você escolhe o seu Wi-Fi para o alto-falante.',
  joinWaiting: 'Aguardando este celular entrar na rede do alto-falante…',
  apNewText:
    'Seu alto-falante ainda não está no seu Wi-Fi, por exemplo porque é novo ou foi redefinido? No modo de configuração, ele cria uma rede própria. Por ela, o SoundTap é instalado e depois você escolhe o seu Wi-Fi.',
  apOpenWifi: 'Abrir configurações de Wi-Fi',
  doneTitle: 'O SoundTap está instalado!',
  doneText:
    'O alto-falante está reiniciando. Em instantes, você poderá controlá-lo no app SoundTap ou em soundtap.local no seu navegador.',
  openSpeaker: 'Ir para o alto-falante',
  stalled: 'A instalação não avança',
  checkHelp: 'Verifique o progresso sem iniciar outra instalação.',
  checkStatus: 'Verificar estado',
  failedTitle: 'Não deu certo',
  retry: 'Tentar novamente',
  cancel: 'Cancelar',
  back: 'Voltar',
  logReach: 'Software da Bose em {ip}:8090',
  logNoReach: 'Sem resposta em {ip}:8090',
  logSpeaker: '{name} ({type})',
  logClock: 'Aguardando o relógio do alto-falante (ele precisa de internet)…',
  logClockLate:
    'O relógio do alto-falante não está acertado: ele não consegue baixar o SoundTap sozinho.',
  logStart: 'Pedido de instalação do SoundTap enviado ao alto-falante',
  logRefused: 'O alto-falante não aceitou o pedido',
  logState: '{state} {percent}%',
  logStuck: 'O software da Bose continua parado: a instalação não começou.',
  logGone: 'O software da Bose parou de responder: reiniciando.',
  logUpload: 'Página de atualização aberta em {ip}:17008',
  logRelease: 'Versão {name}',
  logFetched: '{mb} MB baixados',
  logSent: 'Enviado ao alto-falante',
  logUploadFailed: 'Falha no envio: {why}',
  logDone: 'O SoundTap responde em {ip}',
  stIdle: 'aguardando',
  stChecking: 'verificando o feed de atualizações',
  stDownloading: 'baixando',
  stAuthenticating: 'verificando o pacote',
  stInstalling: 'instalando',
  stCompleted: 'concluído',
  another: 'Instalar em outro alto-falante',
  apKeyPreset: 'Predefinição 2',
  apKeyVolume: 'Volume −',
  apSeeLight: 'A luz pisca em laranja',
  apSeeDisplay: 'Modo de configuração ativado',
  apHoldFor: 'Mantenha Predefinição 2 e Volume − pressionados por 5 segundos.',
  apLight: 'A luz pisca em laranja: o alto-falante cria a própria rede Wi-Fi.',
  apDisplay:
    'A tela mostra Modo de configuração ativado: o alto-falante cria a própria rede Wi-Fi.',
  joinNetwork: 'Escolha a rede {network}. Não é preciso senha.',
};

export default pt;
