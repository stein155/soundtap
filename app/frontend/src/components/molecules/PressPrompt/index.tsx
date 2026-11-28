// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import styled from 'styled-components';
import { useSpeakerResource } from '../../../hooks/speaker/resource';
import { ensureResource } from '../../../hooks/speaker/store';
import { onPressWait } from '../../../lib/base';
import { modelIcon } from '../../../lib/format';
import { useI18n } from '../../../lib/i18n';
import { Bubble, Text } from '../Toast/styled';

// Pinned to the window rather than the TopLayer: it has to show on the setup page too.
const Pinned = styled(Bubble)`
  position: fixed;
  z-index: 90;
`;

// While a request waits for a key held on the speaker, say so. The SoundTouch 300 has no
// buttons of its own: there it is a key on its remote (soundtapd's soundbarKeys).
export function PressPrompt(): ReactElement | null {
  const [speakers, setSpeakers] = useState<readonly string[]>([]);
  useEffect(() => onPressWait(setSpeakers), []);
  if (speakers.length === 0) return null;
  return <Prompt speaker={speakers.at(-1) ?? ''} />;
}

function Prompt({ speaker }: { readonly speaker: string }): ReactElement {
  const { t } = useI18n();
  const settings = useSpeakerResource('settings', speaker);
  useEffect(() => {
    void ensureResource('settings', speaker);
  }, [speaker]);
  const remote = modelIcon(settings?.model) === 'st300';
  return (
    <Pinned role="status">
      <Text>{t(remote ? 'pressToConfirmRemote' : 'pressToConfirm')}</Text>
    </Pinned>
  );
}
