// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { Text, View, type StyleProp, type TextStyle } from 'react-native';
import { Icon, type IconName } from '../../atoms/Icon';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { row as s } from './styles';

// A row's picture: a drawing of its own (a speaker's, as on its card) or an icon, plain or
// on a grey disc (a route to take).
function RowGlyph({
  icon,
  art,
  disc,
  tile,
  danger,
}: {
  readonly icon?: IconName | undefined;
  readonly art?: ReactNode | undefined;
  readonly disc: boolean;
  readonly tile: boolean;
  readonly danger: boolean;
}): ReactElement | null {
  const hasArt = Boolean(art);
  if (hasArt) {
    return (
      <View aria-hidden style={s.art}>
        <View style={s.drawing}>{art}</View>
      </View>
    );
  }
  const Glyph = icon && Icon[icon];
  if (!Glyph) return null;
  return (
    <View aria-hidden style={[s.icon, disc && s.disc, tile && s.tile]}>
      <Glyph
        width={tile ? 20 : 22}
        height={tile ? 20 : 22}
        strokeWidth={1.8}
        style={{ display: 'block', color: danger ? color.danger : color.ink }}
      />
    </View>
  );
}

function labelStyle(
  strong: boolean,
  alone: boolean,
  wraps: boolean,
  danger: boolean
): StyleProp<TextStyle> {
  return [
    s.label,
    strong && s.strong,
    alone ? s.alone : s.besideValue,
    wraps && s.wraps,
    danger && s.danger,
  ];
}

// The icon, label and current value of a settings row; shared by rows that open a page
// (SetItem, Accordion) and switch rows.
// strong: the label in the weight of a name (a speaker), with its desc under it.
// disc: the icon on a grey disc, the label bold with its desc as a sentence under it.
// wraps: the label wraps instead of being cut off (a switch's).
// tile: the icon on a grey tile, for a thing found or paired.
function SettingLabel({
  icon,
  label,
  meta,
  desc,
  art,
  strong = false,
  disc = false,
  tile = false,
  wraps = false,
  danger = false,
}: {
  readonly icon?: IconName | undefined;
  readonly label: string;
  readonly meta?: string | undefined;
  readonly desc?: string | undefined;
  readonly art?: ReactNode | undefined;
  readonly strong?: boolean;
  readonly disc?: boolean;
  readonly tile?: boolean;
  readonly wraps?: boolean;
  readonly danger?: boolean;
}): ReactElement {
  // An empty value is no value: the label is alone on its line.
  const alone = !meta && !desc;
  const red = danger && s.danger;
  return (
    <>
      <RowGlyph icon={icon} art={art} disc={disc} tile={tile} danger={danger} />
      <View style={s.text}>
        <Text
          numberOfLines={wraps ? undefined : 1}
          style={labelStyle(strong || disc, alone, wraps, danger)}
        >
          {label}
        </Text>
        {Boolean(meta) && <Text style={[s.meta, red]}>{meta}</Text>}
        {Boolean(desc) && <Text style={[s.desc, strong && !disc && s.close, red]}>{desc}</Text>}
      </View>
    </>
  );
}

// What ends a row: a chevron for a page of its own, an arrow out of the box for a page
// elsewhere (href), nothing for a row that acts itself.
function RowSign({ external, none }: { readonly external: boolean; readonly none: boolean }) {
  if (none) return null;
  const Glyph = external ? Icon.external : Icon.chevron;
  return (
    <View aria-hidden style={s.chevron}>
      <Glyph
        width={18}
        height={18}
        strokeWidth={2}
        style={{ display: 'block', color: color.ink3 }}
      />
    </View>
  );
}

// A settings row that opens a page of its own, with a chevron that says so. `acts` is a row
// that does something itself instead (turn a speaker off): no chevron. `danger` acts too,
// and erases (a factory reset): red, and no chevron. A speaker's row names it in
// bold with its model under it (desc), and a badge before the chevron says what waits.
// `href` opens a page elsewhere (a project on GitHub) in the browser instead; `tile` puts
// the icon on a grey tile (a server found); `plain` keeps the label regular over its desc.
export function SetItem({
  icon,
  label,
  meta,
  desc,
  art,
  badge,
  inkBadge,
  danger = false,
  acts = false,
  disc = false,
  tile = false,
  plain = false,
  disabled = false,
  expanded,
  href,
  onPress,
}: {
  readonly icon?: IconName | undefined;
  readonly label: string;
  readonly meta?: string | undefined;
  readonly desc?: string | undefined;
  readonly art?: ReactNode | undefined;
  readonly badge?: string | undefined;
  // The badge in ink instead of amber.
  readonly inkBadge?: boolean;
  readonly danger?: boolean;
  readonly acts?: boolean;
  readonly disc?: boolean | undefined;
  readonly tile?: boolean;
  readonly plain?: boolean;
  // Out of reach for now (a speaker's power while it updates).
  readonly disabled?: boolean;
  // A row that folds a choice open under it: whether it is open.
  readonly expanded?: boolean | undefined;
  readonly href?: string | undefined;
  readonly onPress?: (() => void) | undefined;
}): ReactElement {
  const strong = !!desc && !disc && !acts && !plain;
  return (
    <Tap
      disabled={disabled}
      expanded={expanded}
      href={href}
      onPress={onPress}
      style={[s.row, disabled && s.disabled]}
      hoveredStyle={s.hovered}
    >
      <SettingLabel
        icon={icon}
        label={label}
        meta={meta}
        desc={desc}
        art={art}
        strong={strong}
        disc={disc}
        tile={tile}
        danger={danger}
      />
      {Boolean(badge) && <Text style={[s.badge, inkBadge === true && s.inkBadge]}>{badge}</Text>}
      <RowSign external={href !== undefined} none={danger || acts} />
    </Tap>
  );
}

// A settings row that is on or off, with an iOS-style switch; the whole row is the target.
// desc: what the switch does, in a line under its label.
export function SetSwitch({
  icon,
  label,
  desc,
  on,
  disabled,
  onToggle,
}: {
  readonly icon?: IconName | undefined;
  readonly label: string;
  readonly desc?: string | undefined;
  readonly on: boolean;
  readonly disabled?: boolean;
  readonly onToggle: () => void;
}): ReactElement {
  return (
    <Tap
      role="switch"
      checked={on}
      disabled={disabled}
      onPress={onToggle}
      style={[s.row, !!desc && s.roomy, disabled === true && s.disabled]}
      hoveredStyle={s.hovered}
    >
      <SettingLabel icon={icon} label={label} desc={desc} wraps />
      <View aria-hidden style={[s.switch, on && s.switchOn]}>
        <View style={[s.knob, on && s.knobOn]} />
      </View>
    </Tap>
  );
}
