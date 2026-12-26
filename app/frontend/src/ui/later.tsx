// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  Component,
  lazy,
  type ComponentType,
  type LazyExoticComponent,
  type ReactElement,
  type ReactNode,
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

// Keeps a part whose script did not arrive to its own place: what plays stays in reach.
// eslint-disable-next-line react/require-optimization -- a boundary must not skip its children's renders
class Part extends Component<
  { readonly children: ReactNode; readonly onFail: () => void },
  { failed: boolean }
> {
  public override state = { failed: false };

  public static getDerivedStateFromError(): { failed: boolean } {
    return { failed: true };
  }

  public override componentDidCatch(error: Error): void {
    const { onFail } = this.props;
    console.error(error);
    onFail();
  }

  public override render(): ReactNode {
    const { failed } = this.state;
    const { children } = this.props;
    return failed ? <LoadFailed /> : children;
  }
}

// A part of the web page that is not needed to show it, fetched when it is first drawn. When
// the script does not arrive (no Wi-Fi, or the speaker was updated since) the part says so in
// its own place, and is fetched again the next time it is opened.
export function later<P extends object>(
  load: () => Promise<Loaded<P>>
): (props: P) => ReactElement {
  let Loading: LazyExoticComponent<ComponentType<P>> = lazy(load);
  const renew = () => {
    Loading = lazy(load);
  };
  return function Later(props: P): ReactElement {
    return (
      <Part onFail={renew}>
        <Loading {...props} />
      </Part>
    );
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
