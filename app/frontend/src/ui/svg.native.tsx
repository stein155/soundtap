// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The web UI's drawings are SVG elements (atoms/Icon, molecules/ModelArt). The app draws the
// same elements with react-native-svg: this turns one tree into the other, so the drawings
// stay in one place.
import { Children, isValidElement, type ComponentType, type ReactNode } from 'react';
import { View, type DimensionValue } from 'react-native';
import { color as ink } from './tokens';
import Svg, { Circle, Defs, G, LinearGradient, Path, Pattern, Rect, Stop } from 'react-native-svg';

// react-native-svg's elements each type their own props; this table hands them the DOM's
// attributes as they come.
// eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- see above
const NATIVE: Record<string, ComponentType<Record<string, unknown>>> = {
  svg: Svg,
  circle: Circle,
  defs: Defs,
  g: G,
  linearGradient: LinearGradient,
  path: Path,
  pattern: Pattern,
  rect: Rect,
  stop: Stop,
} as never;

// What only the DOM knows. currentColor comes from style.color or a color attribute, as on
// the web; a drawing given neither is in ink, as the web's text around it. The rest of the
// root's style (its place in a row) stays on it.
function nativeProps(props: Record<string, unknown>, root: boolean): Record<string, unknown> {
  const {
    children: _children,
    className: _className,
    'aria-hidden': _hidden,
    style,
    ...rest
  } = props;
  // SVG takes ".5"; react-native-svg wants the leading zero.
  for (const [k, v] of Object.entries(rest)) {
    if (typeof v === 'string' && /^-?\.\d/u.test(v)) rest[k] = v.replace('.', '0.');
  }
  // display: 'block' is the DOM's (an svg is inline there); Yoga only knows flex, contents
  // and none, and logs every other value.
  const {
    color: styled,
    display,
    ...rest2
  } = (style ?? {}) as { color?: string; display?: string };
  const layout = display === undefined || display === 'block' ? rest2 : { ...rest2, display };
  const attr = typeof rest['color'] === 'string' ? rest['color'] : undefined;
  const color = styled ?? attr ?? (root ? ink.ink : undefined);
  return {
    ...rest,
    ...(color === undefined ? {} : { color }),
    ...(root && Object.keys(layout).length > 0 ? { style: layout } : {}),
  };
}

// The width-to-height ratio of a root given a width but no height, from its viewBox.
function aspect(props: Record<string, unknown>): number | null {
  if (props['width'] === undefined || props['height'] !== undefined) return null;
  const box = typeof props['viewBox'] === 'string' ? props['viewBox'].split(/[\s,]+/u) : [];
  const w = Number(box[2]);
  const h = Number(box[3]);
  return w > 0 && h > 0 ? w / h : null;
}

export function nativeSvg(node: ReactNode): ReactNode {
  return Children.map(node, (child): ReactNode => {
    if (!isValidElement<Record<string, unknown>>(child)) return child;
    const el = child;
    if (typeof el.type === 'function') {
      // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- the drawings are function components
      return nativeSvg((el.type as (p: unknown) => ReactNode)(el.props));
    }
    const Native = typeof el.type === 'string' ? NATIVE[el.type] : undefined;
    // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- an element's children are React nodes
    const children = nativeSvg(el.props['children'] as ReactNode);
    if (!Native) return children;
    const props = nativeProps(el.props, el.type === 'svg');
    const ratio = el.type === 'svg' ? aspect(props) : null;
    if (ratio === null) return <Native {...props}>{children}</Native>;
    // A drawing given only a width takes its height from its viewBox, as an <svg> does on
    // the web; react-native-svg would draw it 0 high. A frame of that shape holds it.
    return (
      // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- the root's width, a number or a percentage as on the web
      <View style={{ width: props['width'] as DimensionValue, aspectRatio: ratio }}>
        <Native {...props} width="100%" height="100%">
          {children}
        </Native>
      </View>
    );
  });
}
