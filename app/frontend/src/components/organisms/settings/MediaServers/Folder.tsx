// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement } from 'react';
import { EqualizerBars } from '../../../atoms/EqualizerBars';
import { Icon } from '../../../atoms/Icon';
import { FloatingHint } from '../../../molecules/FloatingHint';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { Sheet } from '../../../molecules/Sheet';
import { SheetEmpty } from '../../../molecules/SheetEmpty';
import { ListLoading } from '../../../molecules/SheetLoading';
import { useI18n } from '../../../../lib/i18n';
import { browseUPnP, isUPnPContainer, playUPnP } from '../../../../lib/api';
import type { UPnPItem, UPnPServer } from '../../../../lib/types';
import { StyleSheet, Text, View } from 'react-native';
import { Tap } from '../../../../ui/Tap';
import { paragraph } from '../../../../ui/roles';
import {
  asDiv,
  bleed,
  color,
  ellipsis,
  gutter,
  inheritFont,
  noWrap,
  weight,
} from '../../../../ui/tokens';

const s = StyleSheet.create({
  // Where in the server the page is: the way down to it, small, at the top of the body.
  head: {
    ...asDiv,
    marginHorizontal: bleed,
    paddingTop: 6,
    paddingHorizontal: gutter,
    paddingBottom: 14,
    backgroundColor: color.surface,
  },
  crumbs: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    overflow: 'hidden',
    fontSize: 13,
    color: color.ink3,
  },
  track: {
    ...asDiv,
    width: '100%',
    minHeight: 52,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingHorizontal: gutter,
    cursor: 'pointer',
  },
  busy: { cursor: 'default' },
  pressed: { backgroundColor: color.surface2 },
  trackText: { ...inheritFont, flexShrink: 1, fontSize: 15, ...weight(400), color: color.ink },
  playing: weight(600),
  // A track's play sign is drawn in outline, as the design's; the playing one has its bars.
  glyph: {
    ...asDiv,
    width: 22,
    height: 22,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
  },
});

interface Folder {
  id: string;
  title: string;
}
const ROOT_FOLDER = '0';

// One server's folders and tracks, one folder at a time.
function useFolder(server: UPnPServer, speaker: string) {
  const { t } = useI18n();
  const [trail, setTrail] = useState<Folder[]>([]);
  const [items, setItems] = useState<UPnPItem[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [playing, setPlaying] = useState<string | null>(null);
  // Only the newest browse may land; an older answer would jump back to where it was sent.
  const seq = useRef(0);
  const browse = async (next: Folder[]) => {
    seq.current += 1;
    const mine = seq.current;
    setBusy(true);
    const found = await browseUPnP(server.usn, next.at(-1)?.id ?? ROOT_FOLDER, speaker);
    if (mine !== seq.current) return;
    setBusy(false);
    if (!found) {
      setError(t('upnpBrowseFailed'));
      return;
    }
    setError('');
    setItems(found);
    setTrail(next);
  };
  const play = async (item: UPnPItem) => {
    if (!item.url) return;
    setBusy(true);
    try {
      const folder = trail.at(-1)?.id ?? ROOT_FOLDER;
      await playUPnP({ url: item.url, name: item.title, server: server.usn, folder }, speaker);
      setError('');
      setPlaying(item.id);
    } catch {
      setError(t('upnpPlayFailed'));
    } finally {
      setBusy(false);
    }
  };
  return { trail, items, busy, error, playing, browse, play };
}

// The folder's contents: its folders under one bar, its tracks under another.
function FolderBody({ folder }: { readonly folder: ReturnType<typeof useFolder> }) {
  const { t } = useI18n();
  const { items, busy } = folder;
  const folders = items?.filter(isUPnPContainer) ?? [];
  const tracks = items?.filter((item) => !isUPnPContainer(item)) ?? [];
  return (
    <>
      {items === null && <ListLoading rows={5} />}
      {items?.length === 0 && <SheetEmpty icon="folder">{t('upnpEmptyFolder')}</SheetEmpty>}
      {folders.length > 0 && (
        <SetMenu title={t('msFolders')}>
          {folders.map((item) => (
            <SetItem
              key={item.id}
              icon="folder"
              label={item.title}
              onPress={() => {
                if (!busy)
                  void folder.browse([...folder.trail, { id: item.id, title: item.title }]);
              }}
            />
          ))}
        </SetMenu>
      )}
      {tracks.length > 0 && (
        <SetMenu title={t('spotifyTracks')}>
          {tracks.map((item) => (
            <Tap
              key={item.id}
              disabled={busy}
              onPress={() => {
                void folder.play(item);
              }}
              style={[s.track, busy && s.busy]}
              pressedStyle={s.pressed}
            >
              <View aria-hidden style={s.glyph}>
                {folder.playing === item.id ? (
                  <EqualizerBars />
                ) : (
                  <Icon.play
                    width={14}
                    height={14}
                    fill="none"
                    stroke="currentColor"
                    strokeWidth={2}
                    strokeLinejoin="round"
                    style={{ display: 'block', color: color.ink }}
                  />
                )}
              </View>
              <Text style={[s.trackText, folder.playing === item.id && s.playing]}>
                {item.title}
              </Text>
            </Tap>
          ))}
        </SetMenu>
      )}
    </>
  );
}

// A media server opened on a page of its own: where in it this is, its folders (a tap goes
// deeper) and its tracks (a tap plays). Back goes up one folder, and from the top back to
// the list of servers; the X leaves the media servers.
export function FolderPage({
  server,
  speaker,
  onBack,
  onExit,
}: {
  readonly server: UPnPServer;
  readonly speaker: string;
  readonly onBack: () => void;
  readonly onExit: () => void;
}): ReactElement {
  const folder = useFolder(server, speaker);
  const { trail } = folder;
  const opened = useRef(false);
  useEffect(() => {
    if (opened.current) return;
    opened.current = true;
    void folder.browse([]);
  });
  const title = trail.at(-1)?.title ?? server.friendlyName;
  return (
    <Sheet
      onBack={
        trail.length > 0
          ? () => {
              void folder.browse(trail.slice(0, -1));
            }
          : onBack
      }
      onExit={onExit}
      headline={title}
      label={title}
      scrollKey={trail.map((f) => f.id).join('>')}
    >
      {trail.length > 0 && (
        <View style={s.head}>
          <Text numberOfLines={1} {...paragraph} style={s.crumbs}>
            {[server.friendlyName, ...trail.map((f) => f.title)].join(' › ')}
          </Text>
        </View>
      )}
      <FolderBody folder={folder} />
      {folder.error !== '' && <FloatingHint error>{folder.error}</FloatingHint>}
    </Sheet>
  );
}
