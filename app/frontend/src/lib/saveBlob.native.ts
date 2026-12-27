// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Directory, File, Paths } from 'expo-file-system';
import { Platform, Share } from 'react-native';

// The app's saveBlob (saveBlob.ts): where the web downloads a file, Android asks for a folder
// to keep it in and iOS offers its share sheet (Save to Files among the rest).
async function bytes(blob: Blob): Promise<Uint8Array> {
  return new Uint8Array(await new Response(blob).arrayBuffer());
}

// The name comes from the speaker: only a plain file name, never a path out of the folder.
const plain = (name: string): string =>
  name.replace(/[^\w.-]+/gu, '_').replace(/^\.+/u, '') || 'soundtap.zip';

// null: the app never needs a second press (saveBlob.ts).
export async function saveBlob(blob: Blob, given: string): Promise<null> {
  const name = plain(given);
  const data = await bytes(blob);
  if (Platform.OS === 'android') {
    const folder = await Directory.pickDirectoryAsync();
    await folder.createFile(name, blob.type || 'application/zip').write(data);
    return null;
  }
  const file = new File(Paths.cache, name);
  if (file.exists) file.delete();
  file.create();
  await file.write(data);
  await Share.share({ url: file.uri });
  return null;
}
