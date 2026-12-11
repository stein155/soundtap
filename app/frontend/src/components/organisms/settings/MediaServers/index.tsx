// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Spinner } from '../../../atoms/Spinner';
import { Frame } from '../../../molecules/SaveBar';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SheetModal } from '../../../molecules/SheetModal';
import { useI18n } from '../../../../lib/i18n';
import {
  browseUPnP,
  getUPnPServers,
  isUPnPContainer,
  searchUPnPServers,
} from '../../../../lib/api';
import type { UPnPServer } from '../../../../lib/types';
import { paragraph } from '../../../../ui/roles';
import { asDiv, color, gutter, inheritFont, leading, weight } from '../../../../ui/tokens';
import { Tile } from '../BluetoothSettings/parts';
import { FolderPage } from './Folder';

const s = StyleSheet.create({
  searching: {
    ...asDiv,
    minHeight: 64,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingHorizontal: gutter,
  },
  searchingText: { ...inheritFont, fontSize: 14, color: color.ink },
  empty: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: 14,
    paddingVertical: 20,
    paddingHorizontal: gutter,
  },
  emptyText: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  emptyTitle: { ...inheritFont, fontSize: 15, ...weight(700), color: color.ink },
  emptyBody: {
    ...inheritFont,
    marginTop: 4,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.ink3,
  },
});

// The servers on the network: read once, and searched for again on request.
function useServers(speaker: string) {
  // undefined while searching; null when the speaker could not say.
  const [servers, setServers] = useState<UPnPServer[] | null | undefined>(undefined);
  // Bumped by "search again"; each value is one discovery round.
  const [round, setRound] = useState(0);
  useEffect(() => {
    let current = true;
    const find = round > 0 ? searchUPnPServers : getUPnPServers;
    void find(speaker).then((found) => current && setServers(found));
    return () => {
      current = false;
    };
  }, [speaker, round]);
  const search = () => {
    setServers(undefined);
    setRound((r) => r + 1);
  };
  return { servers, search };
}

// The names of each server's top-level folders ("Music, Audiobooks"), the line under its
// name: its root is read once per server while the page is open, a server found again by
// "search again" included. Nothing shows while a read runs, when it fails or when the root
// holds no folders.
function useRootFolders(speaker: string, servers: UPnPServer[] | null | undefined) {
  const [folders, setFolders] = useState<Record<string, string>>({});
  const asked = useRef(new Set<string>());
  useEffect(() => {
    for (const { usn } of servers ?? []) {
      if (asked.current.has(usn)) continue;
      asked.current.add(usn);
      void browseUPnP(usn, '0', speaker).then((items) => {
        const names = (items ?? []).filter(isUPnPContainer).map((item) => item.title);
        const line = names.filter(Boolean).join(', ');
        if (line) setFolders((known) => ({ ...known, [usn]: line }));
      });
    }
  }, [speaker, servers]);
  return folders;
}

// Nothing to open: the speaker found no server, or did not answer. Only a search that
// found nothing says what to check.
function NoServers({ title, hint }: { readonly title: string; readonly hint: boolean }) {
  const { t } = useI18n();
  return (
    <SetMenu>
      <View style={s.empty}>
        <Tile icon="server" size={48} />
        <View style={s.emptyText}>
          <Text role="heading" aria-level={2} style={s.emptyTitle}>
            {title}
          </Text>
          {hint && (
            <Text {...paragraph} style={s.emptyBody}>
              {t('msNoneHint')}
            </Text>
          )}
        </View>
      </View>
    </SetMenu>
  );
}

// What the search found: still looking, nothing (or no answer), or the servers to open.
// The line under a server is the only thing the speaker can say about it: the folders at
// its top (useRootFolders).
function ServerList({
  servers,
  folders,
  unreachable,
  onOpen,
}: {
  readonly servers: UPnPServer[] | null | undefined;
  readonly folders: Record<string, string | undefined>;
  readonly unreachable: string;
  readonly onOpen: (server: UPnPServer) => void;
}): ReactElement {
  const { t } = useI18n();
  if (servers === undefined)
    return (
      <SetMenu>
        <View role="status" style={s.searching}>
          <Spinner />
          <Text style={s.searchingText}>{t('msSearching')}</Text>
        </View>
      </SetMenu>
    );
  if (servers === null) return <NoServers title={unreachable} hint={false} />;
  if (servers.length === 0) return <NoServers title={t('msNone')} hint />;
  return (
    <SetMenu title={t('msFound')}>
      {servers.map((server) => (
        <SetItem
          key={server.usn}
          icon="server"
          tile
          label={server.friendlyName}
          desc={folders[server.usn]}
          onPress={() => onOpen(server)}
        />
      ))}
    </SetMenu>
  );
}

// Media servers (UPnP/DLNA, a NAS) on the network, as a list: a tap opens a server on a page
// of its own, where folders open deeper and tracks play on this speaker. speakerName names
// the speaker when it does not answer. onExit leaves the media servers altogether.
export function MediaServers({
  speaker,
  speakerName,
  onExit,
}: {
  readonly speaker: string;
  readonly speakerName: string;
  readonly onExit?: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { servers, search } = useServers(speaker);
  const folders = useRootFolders(speaker, servers);
  const [opened, setOpened] = useState<UPnPServer | null>(null);
  return (
    <>
      <ServerList
        servers={servers}
        folders={folders}
        unreachable={t('msUnreachable', { name: speakerName })}
        onOpen={setOpened}
      />
      {/* A NAS that comes online later must be findable without leaving the page, and a
          speaker that did not answer is asked again the same way. Not while it searches. */}
      {servers !== undefined && (
        <Frame>
          <Button wide variant="ghost" onPress={search}>
            {t('msSearch')}
          </Button>
        </Frame>
      )}
      <SheetModal
        open={!!opened}
        onClose={() => setOpened(null)}
        label={opened?.friendlyName ?? ''}
        variant="page"
      >
        {(close) =>
          opened && (
            <FolderPage
              server={opened}
              speaker={speaker}
              onBack={close}
              onExit={() => {
                close();
                onExit?.();
              }}
            />
          )
        }
      </SheetModal>
    </>
  );
}
