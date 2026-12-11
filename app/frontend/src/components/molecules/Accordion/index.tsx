// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useMemo, useRef, useState, type ReactNode, type ReactElement } from 'react';
import { SetItem } from '../SetItem';
import {
  SubPageContext,
  useSubPageHost,
  type SubPage as Page,
  type SubPageAction,
} from '../../../hooks/useSubPage';
import type { IconName } from '../../atoms/Icon';
import { Animated, StyleSheet } from 'react-native';
import { mark } from '../../../ui/mark';
import { PageBoxes, PageBoxesContext } from '../../../ui/pageSlot';
import { useEnter } from '../../../ui/motion';
import { asDiv, toFoot } from '../../../ui/tokens';
import { Portal } from '../../../ui/portal';

const s = StyleSheet.create({ body: { ...asDiv, ...toFoot, flexDirection: 'column', gap: 12 } });

// A row's own page: its fields and cards straight on the sheet, like any other page. It
// slides in as it opens, as iOS pushes a page. Its boxes say what they are, and each stands
// off the one before it (ui/pageSlot.ts). A page that is not a row's (an integration's) uses
// it too, so its explanation opens it the same way.
export function PageBody({ children }: { readonly children: ReactNode }): ReactElement {
  const pushIn = useEnter({ opacity: 0, translateX: 16 }, 'base', 'enter');
  return (
    <Animated.View {...mark('page-body')} style={[s.body, pushIn]}>
      <Boxes>{children}</Boxes>
    </Animated.View>
  );
}

// The boxes on the page, in order, each standing off the one before it (ui/pageSlot.ts).
function Boxes({ children }: { readonly children: ReactNode }): ReactElement {
  const [boxes] = useState(() => new PageBoxes());
  return <PageBoxesContext.Provider value={boxes}>{children}</PageBoxesContext.Provider>;
}

interface PageProps {
  readonly open: boolean;
  readonly onBack: () => void;
  readonly title: string;
  // A button of the page's own in the header, beside the X.
  readonly action?: SubPageAction | undefined;
  readonly children: ReactNode;
}

// A page of its own, Sonos-style: the list makes way, the header shows the page's title
// and back returns to the list. The page is drawn into the sheet's layer but stays part
// of this component, so a form keeps its edits across it.
export function SubPage({ open, onBack, title, action, children }: PageProps): ReactElement | null {
  const { layer, show } = useSubPageHost();
  const back = useRef(onBack);
  const press = useRef(action?.onPress);
  useEffect(() => {
    back.current = onBack;
    press.current = action?.onPress;
  });
  // Rebuilt only when what the header shows changes: the handlers are read through refs.
  const icon = action?.icon;
  const label = action?.label;
  const disabled = action?.disabled;
  const self = useMemo<Page>(
    () => ({
      title,
      back: () => back.current(),
      action:
        icon && label ? { icon, label, disabled, onPress: () => press.current?.() } : undefined,
    }),
    [title, icon, label, disabled]
  );
  useEffect(() => {
    if (!open) return undefined;
    show(self);
    return () => show(null);
  }, [open, self, show]);
  // A page opened from this page hands the header back when it closes.
  const within = useMemo(
    () => ({
      layer,
      show: (page: Page | null) => show(page ?? self),
    }),
    [layer, show, self]
  );
  const page = (
    <SubPageContext.Provider value={within}>
      <PageBody>{children}</PageBody>
    </SubPageContext.Provider>
  );
  if (!open) return null;
  return layer ? <Portal into={layer}>{page}</Portal> : page;
}

interface Props {
  readonly open: boolean;
  readonly onToggle: () => void;
  readonly icon?: IconName | undefined;
  readonly title: string;
  // One line shown on the row: the current value.
  readonly summary?: string | undefined;
  // Or a sentence under the title that says what the page is for, beside its icon on a
  // grey disc (a route to take).
  readonly desc?: string | undefined;
  // What waits on the page (a new version), in an ink badge before the chevron.
  readonly badge?: string | undefined;
  readonly children: ReactNode;
}

// A settings row that opens a page of its own.
export function Accordion({
  open,
  onToggle,
  icon,
  title,
  summary,
  desc,
  badge,
  children,
}: Props): ReactElement {
  return (
    <>
      <SetItem
        icon={icon}
        label={title}
        meta={summary}
        desc={desc}
        disc={!!desc}
        badge={badge}
        inkBadge
        onPress={onToggle}
      />
      <SubPage open={open} onBack={onToggle} title={title}>
        {children}
      </SubPage>
    </>
  );
}

export interface AccordionRow {
  open: boolean;
  onToggle: () => void;
}

// Keeps at most one row of a group open (initially the one given, if any); returns the
// props for each one.
export function useAccordionGroup<Id extends string>(
  initial: Id | null = null
): (id: Id) => AccordionRow {
  const [openId, setOpenId] = useState<Id | null>(initial);
  return (id: Id) => ({
    open: openId === id,
    onToggle: () => setOpenId((current) => (current === id ? null : id)),
  });
}
