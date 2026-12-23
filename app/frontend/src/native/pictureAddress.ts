// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Platform } from 'react-native';
import { absolute } from '../lib/origin';
import { isSpeakerIPv4 } from '../lib/speakerAddress';

// The home network's own hosts, which iOS lets the app reach over http
// (NSAllowsLocalNetworking in app.json).
const isLocal = (host: string): boolean =>
  isSpeakerIPv4(host) || host.startsWith('[') || /^[^.]+$|\.local$/iu.test(host);

// Where the app loads a picture from. iOS refuses plain http from the internet, which some
// stations' logos are still on: the speaker fetches those (/api/logo). Everything else loads
// straight from where it is, as on the web (lib/artwork.ts logoURL).
export function pictureAddress(uri: string, os: string = Platform.OS): string {
  const host = /^http:\/\/(?<host>\[[^\]]*\]|[^/:?#]+)/iu.exec(uri)?.groups?.['host'];
  if (os !== 'ios' || host === undefined || isLocal(host)) return absolute(uri);
  return absolute(`/api/logo?u=${encodeURIComponent(uri)}`);
}
