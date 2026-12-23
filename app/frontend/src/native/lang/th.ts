// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const th: Record<AppKey, string> = {
  findingSpeakers: 'กำลังค้นหาลำโพง',
  sameWifi: 'ลำโพงในเครือข่าย Wi-Fi นี้จะแสดงที่นี่เอง',
  noSpeakersFound: 'ยังไม่พบลำโพง โทรศัพท์เครื่องนี้อยู่ในเครือข่าย Wi-Fi เดียวกับลำโพงของคุณหรือไม่',
  noSpeakersFoundTV: 'ยังไม่พบลำโพง ทีวีเครื่องนี้อยู่ในเครือข่าย Wi-Fi เดียวกับลำโพงของคุณหรือไม่',
  addByAddress: 'ใส่ที่อยู่เอง',
  addressTitle: 'ลำโพงของคุณมีที่อยู่อะไร',
  addressText: 'ดูได้จากรายการอุปกรณ์ที่เชื่อมต่อในเราเตอร์ของคุณ',
  back: 'กลับ',
  connect: 'เชื่อมต่อ',
  notASpeaker: 'ไม่มีลำโพง SoundTap ตอบสนองที่ที่อยู่นี้',
  welcomeTitle: 'ลำโพง SoundTouch ของคุณ กลับมาเป็นของคุณอีกครั้ง',
  welcomeText: 'SoundTap คือซอฟต์แวร์ใหม่สำหรับลำโพง Bose SoundTouch ลำโพงยังใช้งานได้ต่อไป แม้ไม่มี Bose',
  welcomeMusic: 'วิทยุ, Spotify และเพลงของคุณเอง',
  welcomeMusicText: 'ทั้งหมดจากแอปนี้',
  welcomeHome: 'ใช้งานง่ายๆ ที่บ้าน',
  welcomeHomeText: 'แอปเชื่อมต่อกับลำโพงของคุณโดยตรงในเครือข่ายของคุณเอง ไม่ต้องมีบัญชี',
  welcomeEach: 'ทีละลำโพง',
  welcomeEachText: 'คุณเลือกเองว่าลำโพงตัวไหนจะได้ SoundTap',
  next: 'ถัดไป',
  permTitle: 'ค้นหาลำโพงในเครือข่ายของคุณ',
  permText: 'เพื่อค้นหาลำโพงของคุณ โทรศัพท์จะขอสิทธิ์เข้าถึงอุปกรณ์ในเครือข่ายภายในในขั้นถัดไป ให้เลือก อนุญาต',
  permTextTV: 'เพื่อค้นหาลำโพงของคุณ ทีวีจะขอสิทธิ์เข้าถึงอุปกรณ์ในเครือข่ายภายในในขั้นถัดไป ให้เลือก อนุญาต',
  permNote: 'แอปค้นหาเฉพาะลำโพงเท่านั้น ไม่มีข้อมูลใดออกนอกเครือข่ายของคุณ',
  permGo: 'ดำเนินการต่อ',
  deniedTitle: 'หากไม่มีสิทธิ์เข้าถึง แอปจะหาลำโพงไม่พบ',
  deniedText: 'อนุญาตให้ SoundTap เข้าถึงเครือข่ายภายในในการตั้งค่าของโทรศัพท์ แล้วกลับมาที่นี่',
  deniedTextTV: 'อนุญาตให้ SoundTap เข้าถึงเครือข่ายภายในในการตั้งค่าของทีวี แล้วกลับมาที่นี่',
  openSettings: 'เปิดการตั้งค่า',
  yourSpeakers: 'ลำโพงของคุณ',
  searching: 'กำลังค้นหาในเครือข่าย Wi-Fi ของคุณ…',
  withBose: 'ยังใช้ซอฟต์แวร์ของ Bose',
  install: 'ติดตั้ง',
  boseOnlyNote: 'ยังไม่มีลำโพงที่ใช้ SoundTap ติดตั้ง SoundTap บนลำโพงเพื่อเริ่มต้น',
  notListed: 'ไม่เห็นลำโพงของคุณในรายการใช่ไหม',
  opensAtOnce:
    'หากแอปพบลำโพงที่ใช้ SoundTap แอปจะเปิดลำโพงนั้นทันที ส่วนลำโพงที่ใช้ซอฟต์แวร์ของ Bose คุณติดตั้งได้ภายหลังจากรายการลำโพง',
  widget: 'วิดเจ็ต',
  widgetSpeaker: 'วิดเจ็ตนี้สำหรับลำโพงใด',
  widgetNoSpeaker: 'เปิด SoundTap เพื่อค้นหาลำโพงของคุณ',
};

export default th;
