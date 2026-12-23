// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const zhhant: Record<AppKey, string> = {
  findingSpeakers: '正在尋找揚聲器',
  sameWifi: '這個 Wi-Fi 網路上的揚聲器會自動顯示在這裡。',
  noSpeakersFound: '尚未找到。這支手機是否與您的揚聲器連上同一個 Wi-Fi 網路？',
  noSpeakersFoundTV: '尚未找到。這台電視是否與您的揚聲器連上同一個 Wi-Fi 網路？',
  addByAddress: '手動輸入位址',
  addressTitle: '您的揚聲器位址是什麼？',
  addressText: '您可以在路由器的已連線裝置中找到它。',
  back: '返回',
  connect: '連線',
  notASpeaker: '這個位址上沒有 SoundTap 揚聲器回應。',
  welcomeTitle: '您的 SoundTouch 揚聲器，再次屬於您',
  welcomeText:
    'SoundTap 是適用於 Bose SoundTouch 揚聲器的新軟體。即使沒有 Bose，揚聲器也能繼續使用。',
  welcomeMusic: '電台、Spotify 和您自己的音樂',
  welcomeMusicText: '全都在這個應用程式中。',
  welcomeHome: '就在家中',
  welcomeHomeText: '應用程式在您自己的網路中直接與揚聲器溝通。不需要帳戶。',
  welcomeEach: '逐台選擇',
  welcomeEachText: '由您決定哪些揚聲器安裝 SoundTap。',
  next: '下一步',
  permTitle: '尋找網路中的揚聲器',
  permText: '為了找到您的揚聲器，手機接下來會要求存取區域網路中裝置的權限。請在該處選擇「允許」。',
  permTextTV:
    '為了找到您的揚聲器，電視接下來會要求存取區域網路中裝置的權限。請在該處選擇「允許」。',
  permNote: '應用程式只會尋找揚聲器。任何資料都不會離開您的網路。',
  permGo: '繼續',
  deniedTitle: '沒有存取權限，應用程式就找不到揚聲器',
  deniedText: '請在手機設定中允許 SoundTap 存取區域網路，然後返回這裡。',
  deniedTextTV: '請在電視設定中允許 SoundTap 存取區域網路，然後返回這裡。',
  openSettings: '開啟設定',
  yourSpeakers: '您的揚聲器',
  searching: '正在搜尋您的 Wi-Fi 網路…',
  withBose: '仍在執行 Bose 軟體',
  install: '安裝',
  boseOnlyNote: '還沒有安裝 SoundTap 的揚聲器。在揚聲器上安裝 SoundTap 即可開始。',
  notListed: '清單中沒有您的揚聲器？',
  opensAtOnce:
    '如果應用程式找到安裝了 SoundTap 的揚聲器，會立即開啟它。執行 Bose 軟體的揚聲器，您之後可以從揚聲器清單中安裝。',
  widget: '小工具',
  widgetSpeaker: '此小工具用於哪個揚聲器？',
  widgetNoSpeaker: '開啟 SoundTap 以尋找您的揚聲器',
};

export default zhhant;
