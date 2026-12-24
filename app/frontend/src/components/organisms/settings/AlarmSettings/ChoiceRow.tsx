// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Art, artLook } from '../../../molecules/Art';
import type { RadioKeys } from '../../../../hooks/useRadioKeys';
import { Tap } from '../../../../ui/Tap';
import { a } from './look';

// Something to hear: one of the presets, or what was found in a service.
export interface Choice {
  key: string;
  name: string;
  sub: string;
  logo: string | null;
  on: boolean;
  pick: () => void;
}

// Its row: whether it is the one chosen, its logo, its name and where it is from.
export function ChoiceRow({
  choice: { name, sub, logo, on, pick },
  index,
  keys,
}: {
  readonly choice: Choice;
  readonly index: number;
  readonly keys: RadioKeys;
}): ReactElement {
  return (
    <Tap
      role="radio"
      checked={on}
      tabIndex={keys.tabIndex(index)}
      onKeyDown={keys.onKeyDown}
      onPress={pick}
      style={a.choice}
      hoveredStyle={a.hovered}
      pressedStyle={a.pressed}
    >
      <View aria-hidden style={[a.dot, on && a.dotOn]} />
      <Art src={logo} name={name} look={artLook.choice} />
      <View style={a.choiceText}>
        <Text numberOfLines={1} style={a.choiceName}>
          {name}
        </Text>
        <Text numberOfLines={1} style={a.choiceSub}>
          {sub}
        </Text>
      </View>
    </Tap>
  );
}
