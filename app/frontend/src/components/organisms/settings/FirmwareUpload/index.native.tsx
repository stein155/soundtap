// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { ButtonLink } from '../../../atoms/Button';
import { FormSection } from '../../../atoms/FormSection';
import { Note } from '../../../atoms/Note';
import { useI18n } from '../../../../lib/i18n';
import { absolute } from '../../../../lib/origin';

// The app's side of index.tsx: it has no file picker of its own, so picking a .stu (and its
// .sig) goes through the speaker's web page, which the browser opens.
export function FirmwareUpload(_props: { readonly speaker: string }): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <FormSection spaced>{t('firmware')}</FormSection>
      <Note>{t('firmwareOnWeb')}</Note>
      <ButtonLink variant="ghost" wide href={absolute('/')}>
        {t('firmwareOpenWeb')}
      </ButtonLink>
    </>
  );
}
