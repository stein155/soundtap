// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Hint } from '../../atoms/Hint';
import { placed } from '../../../ui/placed';
import { PageBoxesContext, usePageBox } from '../../../ui/pageSlot';
import { asDiv, asTextBlock, bleed, color, gutter, inheritFont, weight } from '../../../ui/tokens';
import { Rows } from './Rows';

export { RowList, Rows, useAfterRow } from './Rows';

const s = StyleSheet.create({
  // A group with its title above and its note below. The space between two groups comes
  // from the web UI's CSS ([data-group]) until the pages around them are converted.
  group: { ...asDiv, flexDirection: 'column' },
  // Stockholm's section bar, as in the installer: grey, edge to edge, the group's title.
  bar: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 51,
    marginHorizontal: bleed,
    paddingVertical: 4,
    paddingHorizontal: gutter,
    backgroundColor: color.sectionBar,
  },
  // In a bar of its own rather than being the bar: a Text is no flex box in the app, and only
  // Android can centre a line in a taller one.
  title: {
    ...asTextBlock,
    ...inheritFont,
    flexShrink: 1,
    fontSize: 13,
    ...weight(700),
    letterSpacing: 0.5,
    color: color.ink2,
  },
  // What acts on the whole group (Select all), at the bar's end.
  action: { ...asDiv, marginLeft: 'auto', paddingLeft: 12 },
  // A group set apart (the factory reset) has a firmer line above and below it.
  apart: {
    borderTopWidth: 1,
    borderBottomWidth: 1,
    borderStyle: 'solid',
    borderColor: color.borderStrong,
  },
  note: { ...asDiv },
});

// One group of settings rows: an optional title in a grey bar above the card, the rows in
// it, and an optional note under it that explains the group (never a row of its own). An
// action for the whole group (Select all, Add) sits at the end of the title's bar.
export function SetMenu({
  title,
  action,
  note,
  apart,
  children,
}: {
  readonly title?: string | undefined;
  readonly action?: ReactNode;
  readonly note?: ReactNode;
  readonly apart?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  const { own, margin, onY } = usePageBox(title ? 'group' : 'card');
  return (
    <View
      // A landmark only with a name to list it by.
      role={title ? 'region' : undefined}
      {...placed(onY)}
      aria-label={title}
      style={[s.group, own && { marginTop: margin }]}
    >
      <PageBoxesContext.Provider value={null}>
        {Boolean(title) && (
          <View style={s.bar}>
            <Text role="heading" aria-level={2} style={s.title}>
              {title}
            </Text>
            {Boolean(action) && <View style={s.action}>{action}</View>}
          </View>
        )}
        <Rows style={apart === true && s.apart}>{children}</Rows>
        {Boolean(note) && (
          // The hint's own 12 px above it, as the design's notes.
          <View style={s.note}>
            <Hint>{note}</Hint>
          </View>
        )}
      </PageBoxesContext.Provider>
    </View>
  );
}
