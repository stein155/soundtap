// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const ru: Record<AppKey, string> = {
  findingSpeakers: 'Поиск динамиков',
  sameWifi: 'Динамики в этой сети Wi-Fi появятся здесь сами.',
  noSpeakersFound:
    'Пока ничего не найдено. Этот телефон подключен к той же сети Wi-Fi, что и ваши динамики?',
  noSpeakersFoundTV:
    'Пока ничего не найдено. Этот телевизор подключен к той же сети Wi-Fi, что и ваши динамики?',
  addByAddress: 'Ввести адрес вручную',
  addressTitle: 'Какой адрес у вашего динамика?',
  addressText: 'Роутер показывает его в списке подключенных устройств.',
  back: 'Назад',
  connect: 'Подключить',
  notASpeaker: 'По этому адресу не отвечает ни один динамик SoundTap.',
  welcomeTitle: 'Ваши динамики SoundTouch снова ваши',
  welcomeText:
    'SoundTap — новая прошивка для динамиков Bose SoundTouch. Они продолжают работать, даже без Bose.',
  welcomeMusic: 'Радио, Spotify и ваша музыка',
  welcomeMusicText: 'Всё в этом приложении.',
  welcomeHome: 'Просто дома',
  welcomeHomeText:
    'Приложение связывается с динамиками напрямую в вашей собственной сети. Аккаунт не нужен.',
  welcomeEach: 'Динамик за динамиком',
  welcomeEachText: 'Вы сами выбираете, на какие динамики поставить SoundTap.',
  next: 'Далее',
  permTitle: 'Поиск динамиков в вашей сети',
  permText:
    'Чтобы найти динамики, телефон сейчас запросит доступ к устройствам в локальной сети. Выберите там «Разрешить».',
  permTextTV:
    'Чтобы найти динамики, телевизор сейчас запросит доступ к устройствам в локальной сети. Выберите там «Разрешить».',
  permNote: 'Приложение ищет только динамики. Ничего не покидает вашу сеть.',
  permGo: 'Продолжить',
  deniedTitle: 'Без доступа приложение не найдет динамики',
  deniedText: 'Разрешите SoundTap доступ к локальной сети в настройках телефона и вернитесь сюда.',
  deniedTextTV:
    'Разрешите SoundTap доступ к локальной сети в настройках телевизора и вернитесь сюда.',
  openSettings: 'Открыть настройки',
  yourSpeakers: 'Ваши динамики',
  searching: 'Поиск в вашей сети Wi-Fi…',
  withBose: 'Еще с прошивкой Bose',
  install: 'Установить',
  boseOnlyNote: 'Пока нет динамиков с SoundTap. Чтобы начать, установите SoundTap на динамик.',
  notListed: 'Вашего динамика нет в списке?',
  opensAtOnce:
    'Если приложение найдет динамик с SoundTap, оно сразу его откроет. Динамики с прошивкой Bose можно затем установить из списка динамиков.',
  widget: 'Виджет',
  widgetSpeaker: 'Для какого динамика этот виджет?',
  widgetNoSpeaker: 'Откройте SoundTap, чтобы найти динамики',
};

export default ru;
