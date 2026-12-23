// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const zhhans: Record<AppKey, string> = {
  findingSpeakers: '正在查找扬声器',
  sameWifi: '此 Wi-Fi 网络中的扬声器会自动显示在这里。',
  noSpeakersFound: '尚未找到。此手机是否与您的扬声器连接在同一个 Wi-Fi 网络？',
  noSpeakersFoundTV: '尚未找到。此电视是否与您的扬声器连接在同一个 Wi-Fi 网络？',
  addByAddress: '手动输入地址',
  addressTitle: '您的扬声器地址是什么？',
  addressText: '您可以在路由器的已连接设备中找到它。',
  back: '返回',
  connect: '连接',
  notASpeaker: '此地址上没有 SoundTap 扬声器响应。',
  welcomeTitle: '您的 SoundTouch 扬声器，重新属于您',
  welcomeText:
    'SoundTap 是适用于 Bose SoundTouch 扬声器的新软件。即使没有 Bose，扬声器也能继续使用。',
  welcomeMusic: '电台、Spotify 和您自己的音乐',
  welcomeMusicText: '一切尽在此应用中。',
  welcomeHome: '就在家中',
  welcomeHomeText: '应用在您自己的网络中直接与扬声器通信。无需账户。',
  welcomeEach: '逐台选择',
  welcomeEachText: '由您决定哪些扬声器安装 SoundTap。',
  next: '下一步',
  permTitle: '查找网络中的扬声器',
  permText: '为了找到您的扬声器，手机接下来会请求访问本地网络中设备的权限。请在那里选择“允许”。',
  permTextTV: '为了找到您的扬声器，电视接下来会请求访问本地网络中设备的权限。请在那里选择“允许”。',
  permNote: '应用只会查找扬声器。任何数据都不会离开您的网络。',
  permGo: '继续',
  deniedTitle: '没有访问权限，应用将无法找到扬声器',
  deniedText: '请在手机设置中允许 SoundTap 访问本地网络，然后返回此处。',
  deniedTextTV: '请在电视设置中允许 SoundTap 访问本地网络，然后返回此处。',
  openSettings: '打开设置',
  yourSpeakers: '您的扬声器',
  searching: '正在搜索您的 Wi-Fi 网络…',
  withBose: '仍在运行 Bose 软件',
  install: '安装',
  boseOnlyNote: '还没有安装 SoundTap 的扬声器。在扬声器上安装 SoundTap 即可开始。',
  notListed: '列表中没有您的扬声器？',
  opensAtOnce:
    '如果应用找到安装了 SoundTap 的扬声器，会立即打开它。运行 Bose 软件的扬声器，您之后可以从扬声器列表中安装。',
  widget: '小组件',
  widgetSpeaker: '此小组件用于哪个扬声器？',
  widgetNoSpeaker: '打开 SoundTap 以查找您的扬声器',
};

export default zhhans;
