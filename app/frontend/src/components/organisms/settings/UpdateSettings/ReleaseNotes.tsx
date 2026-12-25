// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { paragraph } from '../../../../ui/roles';
import { asDiv, color, inheritFont, leading, mono, weight } from '../../../../ui/tokens';

const st = StyleSheet.create({
  notes: { ...asDiv, marginTop: 10, alignSelf: 'stretch' },
  text: { ...inheritFont, fontSize: 13, lineHeight: leading(13, 1.5), color: color.ink2 },
  para: { marginTop: 6 },
  // A heading inside the notes ("Changes", "Fixes").
  heading: { marginTop: 12, marginBottom: 2, ...weight(700), color: color.ink },
  list: { ...asDiv, marginTop: 2, paddingLeft: 18 },
  item: { ...asDiv, position: 'relative', flexDirection: 'row' },
  next: { marginTop: 2 },
  // The list's disc, in the text's colour, centred on its first line.
  bullet: {
    position: 'absolute',
    left: -12,
    top: 7,
    width: 5,
    height: 5,
    borderRadius: 999,
    backgroundColor: color.ink2,
  },
  strong: weight(700),
  em: { fontStyle: 'italic' },
  // The browser draws code in its own monospace a size smaller.
  code: { ...mono, fontSize: 10.5 },
});

// A release's notes as GitHub keeps them, drawn without Markdown syntax. On the speaker only the
// part from "What changed" on counts: the download steps above it are for the release page. A
// commit's "type(scope): " prefix is left out and its first letter raised. No HTML is built from
// the text: every piece becomes a React text node.
const changedFrom = (md: string): string => {
  const at = md.search(/^#{2,3}\s+What changed\s*$/mu);
  return at < 0 ? md : md.slice(at).replace(/^#{2,3}\s+What changed\s*\n/u, '');
};

const commitPrefix = /^[a-z]+(?:\([^)]*\))?!?:\s+/u;

const plainItem = (s: string): string => {
  const t = s.replace(commitPrefix, '');
  return t.charAt(0).toUpperCase() + t.slice(1);
};

// **bold**, *italic*, `code` and [text](link) inside a line; the link shows as its text. A lone
// asterisk, as in *.stu or 2*3, stays as it is.
function inline(s: string): ReactNode[] {
  const out: ReactNode[] = [];
  const re =
    /\*\*(?<bold>[^*]+)\*\*|\*(?<em>[^*\s](?:[^*]*[^*\s])?)\*(?!\w)|`(?<code>[^`]+)`|\[(?<link>[^\]]+)\]\([^)]*\)/gu;
  let last = 0;
  for (let m = re.exec(s); m; m = re.exec(s)) {
    if (m.index > last) out.push(s.slice(last, m.index));
    const { bold, em, code, link } = m.groups ?? {};
    if (bold)
      out.push(
        <Text key={m.index} style={st.strong}>
          {bold}
        </Text>
      );
    else if (em)
      out.push(
        <Text key={m.index} style={st.em}>
          {em}
        </Text>
      );
    else if (code)
      out.push(
        <Text key={m.index} style={st.code}>
          {code}
        </Text>
      );
    else out.push(link);
    last = re.lastIndex;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}

export function ReleaseNotes({
  id,
  md,
}: {
  readonly id: string;
  readonly md: string;
}): ReactElement {
  const blocks: ReactElement[] = [];
  let items: string[] = [];
  let para: string[] = [];
  const flush = (): void => {
    if (items.length > 0) {
      blocks.push(
        <View key={`l${blocks.length}`} role="list" style={st.list}>
          {items.map((it, i) => (
            <View key={it} role="listitem" style={[st.item, i > 0 && st.next]}>
              <View aria-hidden style={st.bullet} />
              <Text style={st.text}>{inline(plainItem(it))}</Text>
            </View>
          ))}
        </View>
      );
      items = [];
    }
    if (para.length > 0) {
      blocks.push(
        <Text key={`p${blocks.length}`} {...paragraph} style={[st.text, st.para]}>
          {inline(para.join(' '))}
        </Text>
      );
      para = [];
    }
  };
  for (const raw of changedFrom(md).split('\n')) {
    const line = raw.trim();
    const heading = (/^#{1,6}\s+(?<t>.*)$/u.exec(line) ?? /^\*\*(?<t>[^*]+)\*\*$/u.exec(line))
      ?.groups?.['t'];
    const item = (/^[-*]\s+(?<t>.*)$/u.exec(line) ?? /^\d+\.\s+(?<t>.*)$/u.exec(line))?.groups?.[
      't'
    ];
    if (line === '') flush();
    else if (heading !== undefined) {
      flush();
      blocks.push(
        <Text key={`h${blocks.length}`} role="heading" aria-level={4} style={[st.text, st.heading]}>
          {heading}
        </Text>
      );
    } else if (item === undefined) {
      if (items.length > 0) flush();
      para.push(line);
    } else {
      if (para.length > 0) flush();
      items.push(item);
    }
  }
  flush();
  return (
    <View nativeID={id} style={st.notes}>
      {blocks}
    </View>
  );
}
