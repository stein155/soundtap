// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { Text } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Note } from '../../../atoms/Note';
import { Stack } from '../../../atoms/Stack';
import { CoreUpdate, useCoreLatest } from './CoreUpdate';
import { FirmwareUpload } from '../FirmwareUpload';
import { Accordion, useAccordionGroup } from '../../../molecules/Accordion';
import { SetMenu } from '../../../molecules/SetMenu';
import { TrialCard } from '../../TrialSheet/notice';
import { following, openUpdateScreen, runOf } from '../../../../hooks/updates';
import { useI18n, type TranslateFn } from '../../../../lib/i18n';
import { versionLabel } from '../../../../lib/version';
import type { VersionInfo } from '../../../../lib/types';
import { VersionCard, VersionCardLoading } from './VersionCard';
import { InlineLink } from '../../../../ui/InlineLink';

// Bose's own update files, kept by others: the link the installer gives too.
const BOSE_ARCHIVE = 'https://archive.org/download/bose-soundtouch-software-and-firmware/Firmware/';

// Where Bose's file can be found, the link in the sentence.
function ArchiveNote() {
  const { t } = useI18n();
  const [before, after = ''] = t('updatesArchive').split('{link}');
  return (
    <>
      {before}
      <InlineLink href={BOSE_ARCHIVE}>{t('updatesArchiveLink')}</InlineLink>
      {after}
    </>
  );
}

// The other ways to put software on the speaker, each a page of its own: a file of your
// choice, signed or your own unsigned build, or Bose's own update file to go back (the same
// upload, which knows Bose's file). Every upload asks for one press on the speaker, signed
// or not (ADR 0048). The installer sends owners here for the way back.
function OtherWays({ speaker }: { readonly speaker: string }) {
  const { t } = useI18n();
  const page = useAccordionGroup<'upload' | 'bose'>();
  return (
    <SetMenu title={t('updatesOther')} note={<ArchiveNote />}>
      <Accordion
        {...page('upload')}
        icon="upload"
        title={t('updatesUpload')}
        desc={t('updatesUploadSummary')}
      >
        <FirmwareUpload speaker={speaker} />
      </Accordion>
      <Accordion
        {...page('bose')}
        icon="undo"
        title={t('updatesBose')}
        desc={t('updatesBoseSummary')}
      >
        <Stack gap={8}>
          <Hint>{t('updatesBoseHint')}</Hint>
          <FirmwareUpload speaker={speaker} />
        </Stack>
      </Accordion>
    </SetMenu>
  );
}

// What the check found: up to date, or no answer. A clock NTP has not set yet is the one
// reason worth naming: it passes on its own.
function checked(result: { failed: boolean; clockNotSet: boolean }, t: TranslateFn): string {
  const said = result.failed ? t('updateUnavailable') : t('upLatest');
  return result.clockNotSet ? `${said} (${t('errClockNotSet')})` : said;
}

// The Updates page: what an update does under its title, then this speaker's version in one
// card, every speaker at once, and the other ways (a file of your own, Bose's file to go
// back). A newer SoundTap on offer is the card: Core carries the app, so the app's own
// card waits until the speaker runs the newest Core. Otherwise the app's card offers a newer
// app or shows the one it runs. Coming back here while the speaker updates shows the update
// screen again.
export function UpdateSettings({
  speaker,
  version,
}: {
  readonly speaker: string;
  readonly version: VersionInfo | null;
}): ReactElement {
  const { t } = useI18n();
  useEffect(() => {
    if (following(runOf(speaker))) openUpdateScreen(speaker);
  }, [speaker]);
  const firmware = version?.updateMode === 'firmware';
  const [check, setCheck] = useState(0);
  const result = useCoreLatest(speaker, firmware, check, version);
  const core = result?.ref;
  // The speaker's own card waits for the answer: it said "Not checked yet" until then, and
  // gave way to a newer version a moment later.
  const asking = firmware && result === null;
  return (
    <>
      <Note intro>{t('updatesIntro')}</Note>
      <TrialCard speaker={speaker} updates />
      {core && <CoreUpdate key={speaker} speaker={speaker} latest={core} version={version} />}
      {asking && <VersionCardLoading />}
      {!core && !asking && (
        <VersionCard
          kicker={t('upFirmware')}
          title={versionLabel(version) || '—'}
          meta={firmware && result ? <Text role="status">{checked(result, t)}</Text> : undefined}
        >
          {/* Up to date: nothing to do. Only a check that failed is worth another try. */}
          {firmware && result?.failed === true && (
            <Button variant="ghost" wide onPress={() => setCheck(check + 1)}>
              {t('offlineRetry')}
            </Button>
          )}
        </VersionCard>
      )}
      {firmware ? <OtherWays speaker={speaker} /> : <Hint>{t('updatesOnSpeaker')}</Hint>}
    </>
  );
}
