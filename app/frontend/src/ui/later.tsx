// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  lazy,
  useEffect,
  type ComponentType,
  type LazyExoticComponent,
  type ReactElement,
} from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../components/atoms/Button';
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

// A part of the web page that is not needed to show it, fetched when it is first drawn. When
// the script does not arrive (no Wi-Fi, or the speaker was updated since) the part says so in
// its own place, and is fetched again the next time it is opened. Only a script that did not
// arrive stays in that place: a part that breaks while drawing goes to the page's crash screen,
// with what is needed to report it.
export function later<P extends object>(
  load: () => Promise<Loaded<P>>
): (props: P) => ReactElement {
  const fetchPart = (): LazyExoticComponent<ComponentType<P>> =>
    lazy(async () =>
      load().catch((error: unknown) => {
        console.error(error);
        return { default: Failed };
      })
    );
  let Loading = fetchPart();
  let shown = 0;
  // Says the part did not arrive; once that is closed, the next opening fetches it again.
  // Counted, and looked at once the commit is done: a note drawn again at once (a second copy,
  // or a development check that draws everything twice) has not been closed.
  function Failed(): ReactElement {
    useEffect(() => {
      shown += 1;
      return () => {
        shown -= 1;
        queueMicrotask(() => {
          if (shown === 0) Loading = fetchPart();
        });
      };
    }, []);
    return <LoadFailed />;
  }
  return function Later(props: P): ReactElement {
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
