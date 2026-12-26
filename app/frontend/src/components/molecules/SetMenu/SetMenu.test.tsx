// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { Text } from 'react-native';
import { renderWithI18n } from '../../../test/render';
import { SetMenu } from '.';

// A landmark a screen reader lists needs a name; a group without a title is no landmark.
describe('SetMenu', () => {
  it('is a region only with a title, the title its name', () => {
    const view = renderWithI18n(
      <>
        <SetMenu title="Sound">
          <Text>Bass</Text>
        </SetMenu>
        <SetMenu>
          <Text>Reset</Text>
        </SetMenu>
      </>
    );
    expect(view.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual(['Sound']);
  });
});
