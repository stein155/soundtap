// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  Children,
  createContext,
  Fragment,
  isValidElement,
  useContext,
  type ReactElement,
  type ReactNode,
} from 'react';
import { StyleSheet, View, type StyleProp, type ViewStyle } from 'react-native';
import { asDiv, bleed, color } from '../../../ui/tokens';

const s = StyleSheet.create({
  // White rows across the whole width (out through the page's side gutter).
  card: {
    ...asDiv,
    flexDirection: 'column',
    marginHorizontal: bleed,
    backgroundColor: color.surface,
  },
  // A faint hairline between rows from edge to edge, on top of the row's own height as in
  // the design.
  line: { height: 1, backgroundColor: color.border },
});

// Whether a row has another above it in its group: a row that draws a line of its own
// (FieldRow) draws it then.
const AfterRow = createContext(false);

export function useAfterRow(): boolean {
  return useContext(AfterRow);
}

// The rows as they are drawn: a fragment's rows count one by one, and what is not there
// (false, null) not at all.
function rows(children: ReactNode): ReactNode[] {
  return Children.toArray(children).flatMap((child) =>
    isValidElement<{ children?: ReactNode }>(child) && child.type === Fragment
      ? rows(child.props.children)
      : [child]
  );
}

// Rows one under another, each told whether one is above it (useAfterRow): a row that
// draws its own line (FieldRow, ListRow) draws it then.
export function RowList({ children }: { readonly children: ReactNode }): ReactElement {
  return (
    <>
      {rows(children).map((child, i) => (
        <AfterRow.Provider key={isValidElement(child) ? (child.key ?? i) : i} value={i > 0}>
          {child}
        </AfterRow.Provider>
      ))}
    </>
  );
}

// A group's straight card of rows, a hairline between each two.
export function Rows({
  style,
  children,
}: {
  readonly style?: StyleProp<ViewStyle>;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View style={[s.card, style]}>
      {rows(children).map((child, i) => (
        // Each row carries its own key (Children.toArray gives every child one).
        <Fragment key={isValidElement(child) ? (child.key ?? i) : i}>
          {i > 0 && <View style={s.line} />}
          <AfterRow.Provider value={i > 0}>{child}</AfterRow.Provider>
        </Fragment>
      ))}
    </View>
  );
}
