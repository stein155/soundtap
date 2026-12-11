// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Checkbox } from '../../components/atoms/Checkbox';
import { Icon } from '../../components/atoms/Icon';
import { ModelArt } from '../../components/molecules/ModelArt';
import { useDrawingDisc } from '../../components/molecules/ModelArt/disc';
import { modelKey } from '../../components/molecules/ModelArt/model';
import { Tap } from '../../ui/Tap';
import { nativeSvg } from '../../ui/svg.native';
import { color, inheritFont, leading, weight } from '../../ui/tokens';

// The wizard's pieces, as the design's "Installeren" screens draw them.
// A key on the speaker, as stock's own guide draws it: dark, ringed as pressed.
const KEY = 48;
// The ST10's drawing spans 54 × 84 of its 100 × 100 box from (23, 8); the ST20's 86 × 57 from
// (7, 21). The instruction shows only the speaker, at this many pixels to a unit.
const ST10 = { scale: 96 / 54, x: 23, y: 8, width: 96, height: 150 };
const ST20 = { scale: 140 / 86, x: 7, y: 21, width: 140, height: 96 };

const s = StyleSheet.create({
  check: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: 12,
    paddingVertical: 4,
  },
  checkText: {
    ...inheritFont,
    flexShrink: 1,
    fontSize: 14,
    lineHeight: leading(14, 1.45),
    color: color.ink,
  },
  // Setup mode, drawn: the two keys to hold, and what the speaker then shows.
  setup: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-around',
    gap: 10,
    paddingVertical: 20,
    paddingHorizontal: 16,
    backgroundColor: color.surface2,
  },
  keys: { flexDirection: 'row', alignItems: 'center', gap: 12 },
  keyCol: { alignItems: 'center', gap: 6 },
  key: {
    width: KEY,
    height: KEY,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 10,
    backgroundColor: '#2e2f32',
    boxShadow: `0 0 0 3px ${color.surface}, 0 0 0 5px ${color.ink}`,
  },
  keyText: { ...inheritFont, ...weight(700), fontSize: 20, color: '#fff' },
  plus: { ...inheritFont, ...weight(700), marginBottom: 18, fontSize: 20, color: color.ink },
  arrow: { ...inheritFont, fontSize: 22, color: color.ink3 },
  label: { ...inheritFont, ...weight(600), fontSize: 11, color: color.ink },
  speakerCol: { alignItems: 'center', gap: 8 },
  crop: { position: 'relative', overflow: 'hidden' },
  // The ST10's Wi-Fi light on its top, blinking orange.
  light: {
    position: 'absolute',
    top: 20,
    left: 42,
    width: 12,
    height: 12,
    borderRadius: 6,
    backgroundColor: '#ff9a1f',
    boxShadow: '0 0 0 5px rgba(255, 154, 31, 0.3), 0 0 16px 6px rgba(255, 154, 31, 0.5)',
  },
  // The ST20's display, over its centre.
  display: {
    position: 'absolute',
    top: 18,
    left: 36,
    width: 68,
    height: 46,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 4,
    borderRadius: 3,
    backgroundColor: '#000',
  },
  displayText: {
    ...inheritFont,
    ...weight(700),
    fontSize: 8,
    lineHeight: 10,
    textAlign: 'center',
    color: '#fff',
  },
  // The install's end: the speaker on its disc, ticked green.
  disc: {
    position: 'relative',
    width: 148,
    height: 148,
    padding: 22,
    borderRadius: 999,
    backgroundColor: color.surface2,
  },
  tick: {
    position: 'absolute',
    right: 6,
    bottom: 6,
    width: 36,
    height: 36,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    backgroundColor: '#1f7a3a',
    boxShadow: `0 0 0 4px ${color.surface}`,
  },
});

// The consent before anything is written: the whole row is the target.
export function Consent({
  checked,
  label,
  onChange,
}: {
  readonly checked: boolean;
  readonly label: string;
  readonly onChange: (checked: boolean) => void;
}): ReactElement {
  return (
    <Tap
      role="checkbox"
      checked={checked}
      label={label}
      onPress={() => onChange(!checked)}
      style={s.check}
    >
      <Checkbox checked={checked} strong />
      <Text style={s.checkText}>{label}</Text>
    </Tap>
  );
}

// Volume down, as the key shows it.
const volumeDown = nativeSvg(
  <svg width="24" height="24" viewBox="0 0 24 24">
    <path d="M5 9.5v5h3.5l4.5 3.8V5.7L8.5 9.5z" fill="#fff" />
    <path d="M16 12h5" stroke="#fff" strokeWidth="2" />
  </svg>
);

function Key({ face, label }: { readonly face: ReactElement; readonly label: string }) {
  return (
    <View style={s.keyCol}>
      <View style={s.key}>{face}</View>
      <Text style={s.label}>{label}</Text>
    </View>
  );
}

// Part of a speaker's drawing: its body only, at the size the instruction gives it.
function Body({ model, box }: { readonly model: string; readonly box: typeof ST10 }) {
  const side = 100 * box.scale;
  return (
    <View style={[s.crop, { width: box.width, height: box.height }]}>
      <View style={{ position: 'absolute', left: -box.x * box.scale, top: -box.y * box.scale }}>
        <View style={{ width: side, height: side }}>
          <ModelArt model={model} />
        </View>
      </View>
    </View>
  );
}

// How to put the speaker in setup mode (design 28A): hold Preset 2 and Volume down, then
// the ST10's Wi-Fi light blinks orange and the ST20's display says so. Other models show
// the ST10's light, as theirs does.
export function SetupMode({
  model,
  labels,
}: {
  readonly model?: string | undefined;
  readonly labels: {
    readonly preset: string;
    readonly volume: string;
    readonly light: string;
    readonly display: string;
  };
}): ReactElement {
  const display = modelKey(model) === 'st20';
  return (
    <View aria-hidden style={s.setup}>
      <View style={s.keys}>
        <Key face={<Text style={s.keyText}>2</Text>} label={labels.preset} />
        <Text style={s.plus}>+</Text>
        <Key face={<>{volumeDown}</>} label={labels.volume} />
      </View>
      <Text style={s.arrow}>→</Text>
      <View style={s.speakerCol}>
        {display ? (
          <View>
            <Body model="st20" box={ST20} />
            <View style={s.display}>
              <Text style={s.displayText}>{labels.display}</Text>
            </View>
          </View>
        ) : (
          <View>
            <Body model="st10" box={ST10} />
            <View style={s.light} />
          </View>
        )}
        <Text style={s.label}>{display ? labels.display : labels.light}</Text>
      </View>
    </View>
  );
}

// The speaker on its disc with a green tick: SoundTap is on it.
export function Installed({ model }: { readonly model?: string | undefined }): ReactElement {
  const lift = useDrawingDisc();
  return (
    <View aria-hidden style={[s.disc, lift]}>
      <View style={{ width: '100%', height: '100%' }}>
        <ModelArt model={model} />
      </View>
      <View style={s.tick}>
        <Icon.check width={18} height={18} strokeWidth={3} style={{ color: '#fff' }} />
      </View>
    </View>
  );
}
