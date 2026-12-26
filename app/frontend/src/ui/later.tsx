// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  lazy,
  useEffect,
  useEffectEvent,
  useState,
  type ComponentType,
  type LazyExoticComponent,
  type ReactElement,
} from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../components/atoms/Button';
import { useNotify } from '../hooks/useNotify';
import { useI18n } from '../lib/i18n';
import { reload } from './reload';
import { asDiv, color, inheritFont } from './tokens';

const s = StyleSheet.create({
  failed: { ...asDiv, alignItems: 'center', gap: 16, paddingHorizontal: 24, paddingVertical: 32 },
  text: { ...inheritFont, fontSize: 14, lineHeight: 21, textAlign: 'center', color: color.ink2 },
});

// How long after the scripts ran the first page has had the connection to itself.
const AFTER_MS = 2000;

interface Loaded<P> {
  default: ComponentType<P>;
}

function LoadFailed(): ReactElement {
  const { t } = useI18n();
  return (
    <View role="alert" style={s.failed}>
      <Text style={s.text}>{t('crashHint')}</Text>
      <Button variant="stockholm" onPress={reload}>
        {t('reloadNow')}
      </Button>
    </View>
  );
}

// A part that stays drawn once opened, so it can slide away after it closes: whether it is
// open, and how it closes.
interface Kept<P> {
  readonly open: (props: P) => boolean;
  readonly close: (props: P) => void;
}

// A part of the web page that is not needed to show it, fetched when it is first drawn. When
// the script does not arrive (no Wi-Fi, or the speaker was updated since) the part says so in
// its own place, and is fetched again the next time it is opened. Only a script that did not
// arrive stays in that place: a part that breaks while drawing goes to the page's crash screen,
// with what is needed to report it. A part that stays drawn (kept) has no place of its own once
// closed: it closes, says so in the page's toast, and is fetched again when it opens next.
export function later<P extends object>(
  load: () => Promise<Loaded<P>>,
  kept?: Kept<P>
): (props: P) => ReactElement {
  let dead: LazyExoticComponent<ComponentType<P>> | null = null;
  const fetchPart = (): LazyExoticComponent<ComponentType<P>> => {
    const part = lazy(async () =>
      load().catch((error: unknown) => {
        console.error(error);
        dead = part;
        return { default: Failed };
      })
    );
    return part;
  };
  let Loading = fetchPart();
  let shown = 0;
  // Says the part did not arrive; once that is closed, the next opening fetches it again.
  // Counted, and looked at once the commit is done: a note drawn again at once (a second copy,
  // or a development check that draws everything twice) has not been closed.
  function Failed(props: P): ReactElement | null {
    const notify = useNotify();
    const { t } = useI18n();
    const open = kept?.open(props) ?? false;
    useEffect(() => {
      shown += 1;
      return () => {
        shown -= 1;
        queueMicrotask(() => {
          if (shown === 0 && Loading === dead) Loading = fetchPart();
        });
      };
    }, []);
    const toast = useEffectEvent(() => {
      if (!kept || !notify) return;
      notify(t('crashHint'));
      kept.close(props);
    });
    useEffect(() => {
      if (open) toast();
    }, [open]);
    return kept && notify ? null : <LoadFailed />;
  }
  return function Later(props: P): ReactElement {
    const open = kept?.open(props) ?? true;
    const [was, setWas] = useState(open);
    if (was !== open) {
      setWas(open);
      if (open && Loading === dead) Loading = fetchPart();
    }
    return <Loading {...props} />;
  };
}

// The same for a part that is likely opened soon: fetched once the first page had its turn, or
// when it is opened before that. A part drawn all the time (a layer that starts closed) has no
// next opening to fetch it again: when its script did not arrive it says so where it stands
// until the page is reloaded, which is what it offers.
export function soon<P extends object>(load: () => Promise<Loaded<P>>): (props: P) => ReactElement {
  setTimeout(() => {
    load().catch(() => null);
  }, AFTER_MS);
  return later(load);
}
