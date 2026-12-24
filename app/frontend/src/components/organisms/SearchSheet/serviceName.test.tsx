// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeAll, describe, expect, it, vi } from 'vitest';
import { loadLanguage, makeT } from '../../../lib/i18n';
import { renderWithI18n } from '../../../test/render';
import { PresetRow } from '../PresetsSheet/parts';
import { serviceName } from '../../../lib/playback';

const item = (source: string) => ({ source, name: 'De Ochtend', location: 'x', art: '' });

describe('the service of an alarm, scene or preset', () => {
  beforeAll(async () => loadLanguage('ru'));

  it('keeps brand names and names a podcast in the page’s language', () => {
    const ru = makeT('ru');
    expect(serviceName(item('TUNEIN').source, ru)).toBe('TuneIn');
    expect(serviceName(item('PODCAST').source, ru)).toBe('Подкаст');
  });

  it('calls any other station internet radio, unless the caller has no name for it', () => {
    const ru = makeT('ru');
    expect(serviceName('AIRPLAY', ru)).toBe('AirPlay');
    expect(serviceName('LOCAL_INTERNET_RADIO', ru)).toBe('TuneIn');
    expect(serviceName(undefined, ru)).toBe('TuneIn');
    expect(serviceName('LOCAL_INTERNET_RADIO', ru, '')).toBe('');
  });

  it('says it under a preset', () => {
    const view = renderWithI18n(
      <PresetRow
        slot={1}
        preset={{
          slot: 1,
          source: 'PODCAST',
          name: 'De Ochtend',
          tuneInId: null,
          location: 'new:x',
          logo: '',
        }}
        speaker=""
        state="idle"
        canStore={false}
        onPlay={vi.fn()}
        onEmpty={vi.fn()}
        onStore={vi.fn()}
      />,
      { lang: 'ru' }
    );
    expect(view.getByText('Подкаст')).toBeTruthy();
  });
});
