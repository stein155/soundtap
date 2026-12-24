// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { ScrollView, Text, View } from 'react-native';
import { EqualizerBars } from '../../atoms/EqualizerBars';
import { Spinner } from '../../atoms/Spinner';
import { HoldKey } from '../../atoms/HoldKey';
import { Icon } from '../../atoms/Icon';
import { Art, artLook } from '../../molecules/Art';
import { SheetModal, useSheetScroll } from '../../molecules/SheetModal';
import { useI18n, type TranslateFn } from '../../../lib/i18n';
import { logoURL } from '../../../lib/artwork';
import { isScene } from '../../../lib/scenes';
import type { RowState } from '../../../lib/station';
import type { Preset } from '../../../lib/types';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import { color, noLayer, noScrollbar } from '../../../ui/tokens';
import { p } from './look';

// A glyph at a size, in a colour.
const glyph = (size: number, c: string) =>
  ({
    width: size,
    height: size,
    style: { display: 'block', color: c },
  }) as const;

const SERVICE: Partial<Record<string, string>> = { SPOTIFY: 'Spotify' };

// Where a preset's sound comes from; for a scene, that it is one. Brand names are not
// translated; a podcast is named in the page's language.
function serviceOf(preset: Preset, t: TranslateFn): string {
  if (isScene(preset)) return t('scene');
  if (preset.source === 'PODCAST') return t('podSource');
  return SERVICE[preset.source ?? ''] ?? 'TuneIn';
}

interface RowProps {
  readonly slot: number;
  readonly preset: Preset | null;
  readonly speaker: string;
  readonly state: RowState;
  readonly canStore: boolean;
  readonly onPlay: () => void;
  // On a TV the remote starts here: the slot that plays, or the first.
  readonly focusFirst?: boolean | undefined;
  readonly onEmpty: () => void;
  readonly onStore: () => void;
}

// One preset: tap plays it (an empty one says how to fill it), a long press stores what
// plays, as in Stockholm.
export function PresetRow({
  slot,
  preset,
  speaker,
  state,
  canStore,
  onPlay,
  onEmpty,
  onStore,
  focusFirst,
}: RowProps): ReactElement {
  const { t } = useI18n();
  const name = preset?.name.trim() || '?';
  const active = state !== 'idle';
  const store = canStore ? onStore : undefined;
  return (
    <View role="listitem" style={[p.row, slot > 1 && p.between, active && p.active]}>
      <Tap
        onPress={preset ? onPlay : onEmpty}
        onLongPress={store}
        preferredFocus={focusFirst}
        style={p.main}
        pressedStyle={p.pressed}
      >
        <Text style={p.num}>{slot}</Text>
        {preset ? (
          <Art src={logoURL(preset, speaker)} name={name} look={artLook.preset} />
        ) : (
          <View aria-hidden style={[p.empty, { width: 56, height: 56 }]} />
        )}
        <View style={p.text}>
          <Text numberOfLines={1} style={[p.name, active && p.bold, !preset && p.open]}>
            {preset ? name : t('presetOpen')}
          </Text>
          {preset && <Text style={p.source}>{serviceOf(preset, t)}</Text>}
        </View>
        {state === 'playing' && <EqualizerBars />}
        {state === 'starting' && <Spinner small />}
      </Tap>
      <HoldKey label={t('moreFor', { name: String(slot) })} onPress={store} style={p.remove} />
    </View>
  );
}

// What a tap on an empty preset says, on a page of its own as in Stockholm.
export function EmptyPreset({
  open,
  onClose,
}: {
  readonly open: boolean;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onClose} label={t('presetEmptyTitle')} variant="page">
      <View style={p.blank}>
        <Icon.info {...glyph(26, color.ink2)} />
        <Text role="heading" aria-level={2} style={p.blankTitle}>
          {t('presetEmptyTitle')}
        </Text>
        <Text {...paragraph} style={p.blankText}>
          {t('presetEmptyHint')}
        </Text>
        <Tap onPress={onClose} style={p.ok} pressedStyle={p.dim}>
          <Text style={p.okText}>{t('ok')}</Text>
        </Tap>
      </View>
    </SheetModal>
  );
}

// The sheet's grip and title, with its X.
export function PageHead({ close }: { readonly close: () => void }): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <View aria-hidden style={p.grip} />
      <View style={p.head}>
        <View style={p.side} />
        <Text numberOfLines={1} role="heading" aria-level={2} style={p.headTitle}>
          {t('presetsAndFavorites')}
        </Text>
        <Tap label={t('close')} onPress={close} style={p.close} pressedStyle={p.dim}>
          <Icon.close {...glyph(22, color.ink)} />
        </Tap>
      </View>
    </>
  );
}

// A section's bar: its title, which names the list under it.
export function SectionBar({
  id,
  title,
}: {
  readonly id: string;
  readonly title: string;
}): ReactElement {
  return (
    <View style={p.bar}>
      <Text role="heading" aria-level={2} nativeID={id} style={p.barText}>
        {title}
      </Text>
    </View>
  );
}

// The sheet's list under its head, which tells the sheet whether it is at its top.
export function SheetList({ children }: { readonly children: ReactNode }): ReactElement {
  const report = useSheetScroll();
  return (
    <ScrollView
      style={[p.list, noLayer, noScrollbar]}
      showsVerticalScrollIndicator={false}
      contentContainerStyle={[p.listIn, noLayer]}
      scrollEventThrottle={16}
      onScroll={(e) => report(e.nativeEvent.contentOffset.y)}
    >
      {children}
    </ScrollView>
  );
}
