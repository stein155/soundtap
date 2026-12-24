// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { Text, View } from 'react-native';
import { Checkbox } from '../../atoms/Checkbox';
import { Spinner } from '../../atoms/Spinner';
import { SetMenu } from '../../molecules/SetMenu';
import { SheetHead } from '../../molecules/SheetHead';
import {
  slotList,
  useCopyPresets,
  writtenLines,
  type CopyTarget,
} from '../../../hooks/useCopyPresets';
import type { Room } from '../../../hooks/useRooms';
import { useI18n, type TranslateFn } from '../../../lib/i18n';
import type { Preset } from '../../../lib/types';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import { sp } from '../SpeakersSheet/look';
import { Disc, SheetBody } from '../SpeakersSheet/parts';
import { p } from './look';

// What a speaker's row says under its name before the copy.
function before({ state, changes, alarms, linkSpotify }: CopyTarget, t: TranslateFn): string[] {
  if (state === 'reading') return [t('loading')];
  if (state === 'silent') return [t('offline')];
  if (state === 'same') return [t('copyPresetsSame')];
  return [
    t('copyPresetsChanges', { slots: slotList(changes) }),
    // Two alarms can say the same: one line.
    ...new Set(alarms.map(({ time, plays }) => t('copyPresetsAlarm', { time, name: plays.name }))),
    ...(linkSpotify ? [t('copyPresetsSpotify')] : []),
  ];
}

// A speaker's name with what there is to say of it, a line each.
function Lines({
  name,
  lines,
  live = false,
}: {
  readonly name: string;
  readonly lines: string[];
  // A result, read out as it comes in.
  readonly live?: boolean;
}): ReactElement {
  return (
    <View style={sp.text}>
      <Text style={sp.name}>{name}</Text>
      <View role={live ? 'status' : undefined}>
        {lines.map((line) => (
          <Text key={line} style={p.copyLine}>
            {line}
          </Text>
        ))}
      </View>
    </View>
  );
}

// A speaker to copy to: its drawing, its name with what changes there, and a box to tick.
function PickRow({
  target,
  busy,
  onToggle,
}: {
  readonly target: CopyTarget;
  readonly busy: boolean;
  readonly onToggle: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { room, state, picked } = target;
  const can = state === 'changes';
  return (
    <Tap
      role="checkbox"
      checked={picked && can}
      disabled={!can || busy}
      onPress={onToggle}
      style={[sp.row, !can && sp.off]}
    >
      <Disc model={room.model} small />
      <Lines name={room.name} lines={before(target, t)} />
      {busy && picked && can ? <Spinner small /> : <Checkbox checked={picked && can} strong />}
    </Tap>
  );
}

// How the copy to a speaker went, with its Undo.
function ResultRow({
  target: { room, outcome },
  onUndo,
}: {
  readonly target: CopyTarget;
  readonly onUndo: () => void;
}): ReactElement | null {
  const { t } = useI18n();
  if (!outcome) return null;
  const { written, undone, undoing = false } = outcome;
  return (
    <View style={[sp.row, p.copyResult]}>
      <Disc model={room.model} small />
      <Lines name={room.name} lines={writtenLines(undone ?? written, t, !!undone)} live />
      {!undone && written.done.length > 0 && (
        <Tap
          label={t('undoOn', { name: room.name })}
          onPress={onUndo}
          busy={undoing}
          style={p.undo}
          pressedStyle={p.dim}
        >
          {undoing ? <Spinner small /> : <Text style={p.undoText}>{t('undo')}</Text>}
        </Tap>
      )}
    </View>
  );
}

// The sheet's button: copies to the ticked speakers, and closes the sheet once that is done.
function Go({
  off = false,
  onPress,
  children,
}: {
  readonly off?: boolean;
  readonly onPress: () => void;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={sp.actions}>
      <Tap disabled={off} onPress={onPress} style={[sp.primary, off && sp.off]}>
        <Text style={sp.primaryText}>{children}</Text>
      </Tap>
    </View>
  );
}

// The sheet's contents, mounted while it shows: every time it opens it reads the speakers anew.
export function CopySheet({
  presets,
  rooms,
  close,
}: {
  readonly presets: (Preset | null)[];
  readonly rooms: readonly Room[];
  readonly close: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { targets, phase, left, toggle, copy, undo } = useCopyPresets(presets, rooms);
  const done = phase === 'done';
  const results = targets.filter((target) => target.outcome);
  const ready = targets.some((target) => target.picked && target.state === 'changes');
  return (
    <>
      <SheetHead title={t('copyPresetsTitle')} onClose={close} />
      <SheetBody>
        <SetMenu title={t('speakers')} note={done ? undefined : t('copyPresetsNote')}>
          {done
            ? results.map((target) => (
                <ResultRow
                  key={target.room.id}
                  target={target}
                  onUndo={() => {
                    void undo(target.room.id);
                  }}
                />
              ))
            : targets.map((target) => (
                <PickRow
                  key={target.room.id}
                  target={target}
                  busy={phase === 'copying'}
                  onToggle={() => toggle(target.room.id)}
                />
              ))}
        </SetMenu>
        {left.length > 0 && !done && (
          <Text {...paragraph} style={p.copyLeft}>
            {t('copyPresetsLeft', { slots: slotList(left) })}
          </Text>
        )}
        {done ? (
          <Go onPress={close}>{t('close')}</Go>
        ) : (
          <Go
            off={!ready || phase === 'copying'}
            onPress={() => {
              void copy();
            }}
          >
            {t('copyPresetsGo')}
          </Go>
        )}
      </SheetBody>
    </>
  );
}
