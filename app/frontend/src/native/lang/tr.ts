// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const tr: Record<AppKey, string> = {
  findingSpeakers: 'Hoparlörler aranıyor',
  sameWifi: 'Bu Wi-Fi ağındaki hoparlörler burada kendiliğinden görünür.',
  noSpeakersFound: 'Henüz bulunamadı. Bu telefon hoparlörlerinizle aynı Wi-Fi ağında mı?',
  noSpeakersFoundTV: 'Henüz bulunamadı. Bu televizyon hoparlörlerinizle aynı Wi-Fi ağında mı?',
  addByAddress: 'Adresi kendiniz girin',
  addressTitle: 'Hoparlörünüzün adresi nedir?',
  addressText: 'Modeminiz bunu bağlı cihazlar arasında gösterir.',
  back: 'Geri',
  connect: 'Bağlan',
  notASpeaker: 'Bu adreste yanıt veren bir SoundTap hoparlörü yok.',
  welcomeTitle: 'SoundTouch hoparlörleriniz, yeniden sizin',
  welcomeText:
    'SoundTap, Bose SoundTouch hoparlörleri için yeni bir yazılımdır. Hoparlörleriniz Bose olmadan da çalışmaya devam eder.',
  welcomeMusic: 'Radyo, Spotify ve kendi müzikleriniz',
  welcomeMusicText: 'Hepsi bu uygulamadan.',
  welcomeHome: 'Sadece evde',
  welcomeHomeText: 'Uygulama, kendi ağınızda hoparlörlerinizle doğrudan konuşur. Hesap gerekmez.',
  welcomeEach: 'Hoparlör hoparlör',
  welcomeEachText: 'Hangi hoparlörlere SoundTap kurulacağını siz seçersiniz.',
  next: 'İleri',
  permTitle: 'Ağınızdaki hoparlörleri bulun',
  permText:
    'Hoparlörlerinizi bulmak için telefonunuz birazdan yerel ağdaki cihazlara erişim izni isteyecek. Orada İzin ver’i seçin.',
  permTextTV:
    'Hoparlörlerinizi bulmak için televizyonunuz birazdan yerel ağdaki cihazlara erişim izni isteyecek. Orada İzin ver’i seçin.',
  permNote: 'Uygulama yalnızca hoparlörleri arar. Ağınızın dışına hiçbir şey çıkmaz.',
  permGo: 'Devam',
  deniedTitle: 'Erişim olmadan uygulama hoparlör bulamaz',
  deniedText: 'Telefonunuzun ayarlarında SoundTap’e yerel ağ erişimi izni verin ve geri dönün.',
  deniedTextTV:
    'Televizyonunuzun ayarlarında SoundTap’e yerel ağ erişimi izni verin ve geri dönün.',
  openSettings: 'Ayarları aç',
  yourSpeakers: 'Hoparlörleriniz',
  searching: 'Wi-Fi ağınız aranıyor…',
  withBose: 'Hâlâ Bose yazılımıyla',
  install: 'Kur',
  boseOnlyNote: 'Henüz SoundTap yüklü hoparlör yok. Başlamak için bir hoparlöre SoundTap kurun.',
  notListed: 'Hoparlörünüz listede yok mu?',
  opensAtOnce:
    'Uygulama SoundTap yüklü bir hoparlör bulursa onu hemen açar. Bose yazılımlı hoparlörlere daha sonra hoparlör listesinden kurulum yapabilirsiniz.',
  widget: 'Widget',
  widgetSpeaker: 'Bu widget hangi hoparlör için?',
  widgetNoSpeaker: 'Hoparlörlerinizi bulmak için SoundTap’i açın',
};

export default tr;
