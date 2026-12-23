// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const ja: Record<AppKey, string> = {
  findingSpeakers: 'スピーカーを探しています',
  sameWifi: 'このWi-Fiネットワーク上のスピーカーは、自動的にここに表示されます。',
  noSpeakersFound:
    'まだ見つかりません。このスマートフォンはスピーカーと同じWi-Fiネットワークに接続されていますか？',
  noSpeakersFoundTV:
    'まだ見つかりません。このテレビはスピーカーと同じWi-Fiネットワークに接続されていますか？',
  addByAddress: 'アドレスを直接入力',
  addressTitle: 'スピーカーのアドレスは？',
  addressText: 'ルーターの接続デバイス一覧で確認できます。',
  back: '戻る',
  connect: '接続',
  notASpeaker: 'このアドレスで応答するSoundTapスピーカーはありません。',
  welcomeTitle: 'SoundTouchスピーカーを、もう一度あなたのものに',
  welcomeText:
    'SoundTapはBose SoundTouchスピーカー用の新しいソフトウェアです。Boseがなくても使い続けられます。',
  welcomeMusic: 'ラジオ、Spotify、自分の音楽',
  welcomeMusicText: 'すべてこのアプリから。',
  welcomeHome: '家の中だけで',
  welcomeHomeText:
    'アプリはご自宅のネットワーク内でスピーカーと直接やり取りします。アカウントは不要です。',
  welcomeEach: 'スピーカーごとに',
  welcomeEachText: 'SoundTapを入れるスピーカーはご自身で選べます。',
  next: '次へ',
  permTitle: 'ネットワーク上のスピーカーを探す',
  permText:
    'スピーカーを探すため、この後スマートフォンがローカル ネットワーク上のデバイスへのアクセスを求めます。そこで「許可」を選んでください。',
  permTextTV:
    'スピーカーを探すため、この後テレビがローカル ネットワーク上のデバイスへのアクセスを求めます。そこで「許可」を選んでください。',
  permNote: 'アプリが探すのはスピーカーだけです。ネットワークの外には何も送られません。',
  permGo: '続ける',
  deniedTitle: 'アクセスがないとスピーカーを見つけられません',
  deniedText:
    'スマートフォンの設定でSoundTapの「ローカル ネットワーク」を許可してから、戻ってきてください。',
  deniedTextTV:
    'テレビの設定でSoundTapの「ローカル ネットワーク」を許可してから、戻ってきてください。',
  openSettings: '設定を開く',
  yourSpeakers: 'お使いのスピーカー',
  searching: 'Wi-Fiネットワークを検索しています…',
  withBose: 'Boseのソフトウェアのまま',
  install: 'インストール',
  boseOnlyNote:
    'SoundTapのスピーカーはまだありません。まずスピーカーにSoundTapをインストールしてください。',
  notListed: 'スピーカーが一覧にありませんか？',
  opensAtOnce:
    'SoundTapのスピーカーが見つかると、アプリはすぐにそれを開きます。Boseのソフトウェアのスピーカーには、その後スピーカー一覧からインストールできます。',
  widget: 'ウィジェット',
  widgetSpeaker: 'このウィジェットで操作するスピーカーは？',
  widgetNoSpeaker: 'SoundTapを開いてスピーカーを探してください',
};

export default ja;
