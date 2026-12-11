// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useState, type ReactElement } from 'react';
import { Button } from '../../../atoms/Button';
import { TextField } from '../../../atoms/TextField';
import { LabeledField } from '../../../molecules/LabeledField';
import { Frame } from '../../../molecules/SaveBar';
import { CustomStationHelp } from '../CustomStationHelp';
import { useI18n } from '../../../../lib/i18n';
import { isStreamUrl } from '../../../../lib/station';
import type { Station } from '../../../../lib/types';
import { SubmitContext } from '../../../../ui/submit';
import { StyleSheet, Text, View } from 'react-native';
import { paragraph } from '../../../../ui/roles';
import { asDiv, asTextBlock, color, inheritFont, leading } from '../../../../ui/tokens';

const s = StyleSheet.create({
  form: { ...asDiv, flexDirection: 'column', gap: 12, paddingTop: 14 },
  text: {
    ...asTextBlock,
    ...inheritFont,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.ink3,
  },
  small: { fontSize: 12, lineHeight: leading(12, 1.5) },
});

// What ffmpeg on the speaker has decoders and demuxers for (os/configs/soundtap_defconfig).
const STREAM_FORMATS = 'MP3, MP4-AAC, ALAC, AAC, HEAAC, HLS, OGG, Vorbis, Opus, FLAC, WAV';

// What a preset can hold, and Stockholm's length for a name.
const MAX_URL = 512;
const MAX_NAME = 32;

// Play from a link: a stream that is in no directory, as Stockholm's Custom Station page
// has it. From here on it is a station like any other, with the URL as its id (ADR 0041).
// What to check when it does not play folds open under the form.
export function CustomStation({
  onStream,
}: {
  readonly onStream: (station: Station) => void;
}): ReactElement {
  const { t } = useI18n();
  const [url, setUrl] = useState('');
  const [name, setName] = useState('');
  const [submitted, setSubmitted] = useState(false);
  const stream = url.trim();
  const station = name.trim();

  let urlProblem: string | null = null;
  if (!stream) urlProblem = t('requiredField');
  else if (!isStreamUrl(stream))
    urlProblem = /^https?:\/\//iu.test(stream) ? t('customHelpInvalid') : t('urlScheme');
  const nameProblem = station ? null : t('requiredField');

  const send = useCallback((): void => {
    setSubmitted(true);
    if (urlProblem !== null || nameProblem !== null) return;
    onStream({ tuneInId: stream, name: station, tagline: '', genre: '', country: '', logo: '' });
  }, [urlProblem, nameProblem, onStream, stream, station]);

  return (
    <>
      <View style={s.form}>
        <SubmitContext.Provider value={send}>
          <Text {...paragraph} style={s.text}>
            {t('customStationIntro')}
          </Text>
          <Text {...paragraph} style={[s.text, s.small]}>
            {t('supportedFormats')} {STREAM_FORMATS}
          </Text>
          <LabeledField
            id="custom-url"
            label={t('streamUrl')}
            error={submitted ? urlProblem : null}
          >
            <TextField
              id="custom-url"
              value={url}
              onChangeText={(text) => setUrl(text)}
              inputMode="url"
              maxLength={MAX_URL}
              exact
            />
          </LabeledField>
          <LabeledField id="custom-name" label={t('name')} error={submitted ? nameProblem : null}>
            <TextField
              id="custom-name"
              value={name}
              onChangeText={(text) => setName(text)}
              placeholder={t('customStationNameExample')}
              maxLength={MAX_NAME}
            />
          </LabeledField>
          <Text {...paragraph} style={[s.text, s.small]}>
            {t('customStationFooter')}
          </Text>
        </SubmitContext.Provider>
      </View>
      <CustomStationHelp />
      {/* The form's one action, in the bar at the bottom of the page as every form's. */}
      <Frame>
        <Button variant="stockholm" wide submit onPress={send}>
          {t('streamStation')}
        </Button>
      </Frame>
    </>
  );
}
