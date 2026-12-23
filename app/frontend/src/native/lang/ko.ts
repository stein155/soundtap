// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const ko: Record<AppKey, string> = {
  findingSpeakers: '스피커 찾는 중',
  sameWifi: '이 Wi-Fi 네트워크의 스피커가 여기에 자동으로 표시됩니다.',
  noSpeakersFound:
    '아직 찾지 못했습니다. 이 휴대폰이 스피커와 같은 Wi-Fi 네트워크에 연결되어 있습니까?',
  noSpeakersFoundTV:
    '아직 찾지 못했습니다. 이 TV가 스피커와 같은 Wi-Fi 네트워크에 연결되어 있습니까?',
  addByAddress: '주소 직접 입력',
  addressTitle: '스피커 주소가 무엇입니까?',
  addressText: '공유기의 연결된 기기 목록에서 확인할 수 있습니다.',
  back: '뒤로',
  connect: '연결',
  notASpeaker: '이 주소에서 응답하는 SoundTap 스피커가 없습니다.',
  welcomeTitle: '내 SoundTouch 스피커를 다시 내 것으로',
  welcomeText:
    'SoundTap은 Bose SoundTouch 스피커용 새 소프트웨어입니다. Bose 없이도 계속 작동합니다.',
  welcomeMusic: '라디오, Spotify, 내 음악',
  welcomeMusicText: '모두 이 앱에서.',
  welcomeHome: '집 안에서 간단하게',
  welcomeHomeText: '앱은 내 네트워크 안에서 스피커와 직접 통신합니다. 계정이 필요 없습니다.',
  welcomeEach: '스피커별로',
  welcomeEachText: 'SoundTap을 설치할 스피커는 직접 선택합니다.',
  next: '다음',
  permTitle: '네트워크에서 스피커 찾기',
  permText:
    '스피커를 찾기 위해 휴대폰이 곧 로컬 네트워크의 기기에 대한 액세스 권한을 요청합니다. 그때 허용을 선택하십시오.',
  permTextTV:
    '스피커를 찾기 위해 TV가 곧 로컬 네트워크의 기기에 대한 액세스 권한을 요청합니다. 그때 허용을 선택하십시오.',
  permNote: '앱은 스피커만 찾습니다. 네트워크 밖으로 나가는 것은 없습니다.',
  permGo: '계속',
  deniedTitle: '액세스 권한이 없으면 스피커를 찾을 수 없습니다',
  deniedText: '휴대폰 설정에서 SoundTap의 로컬 네트워크 권한을 허용한 다음 돌아오십시오.',
  deniedTextTV: 'TV 설정에서 SoundTap의 로컬 네트워크 권한을 허용한 다음 돌아오십시오.',
  openSettings: '설정 열기',
  yourSpeakers: '내 스피커',
  searching: 'Wi-Fi 네트워크 검색 중…',
  withBose: '아직 Bose 소프트웨어 사용 중',
  install: '설치',
  boseOnlyNote:
    '아직 SoundTap이 설치된 스피커가 없습니다. 시작하려면 스피커에 SoundTap을 설치하십시오.',
  notListed: '스피커가 목록에 없습니까?',
  opensAtOnce:
    '앱이 SoundTap 스피커를 찾으면 바로 엽니다. Bose 소프트웨어가 있는 스피커는 그 다음 스피커 목록에서 설치할 수 있습니다.',
  widget: '위젯',
  widgetSpeaker: '이 위젯은 어떤 스피커용입니까?',
  widgetNoSpeaker: 'SoundTap을 열어 스피커를 찾으십시오',
};

export default ko;
