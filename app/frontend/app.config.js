// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The phone app's Expo config: app.json, with the version of the SoundTap release it is built
// from, and release builds signed with the Play upload key when this machine holds one.
const { execFileSync } = require('node:child_process');
const { withAppBuildGradle } = require('expo/config-plugins');

// The newest release tag, e.g. 0.1.0-alpha.28; app.json's version where git has none (a copy
// of the tree without its history).
function releaseVersion(fallback) {
  try {
    const tag = execFileSync('git', ['describe', '--tags', '--abbrev=0', '--match', 'v*'], {
      cwd: __dirname,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim();
    return tag.replace(/^v/u, '') || fallback;
  } catch {
    return fallback;
  }
}

// Play wants a number that only goes up: major, minor and patch, then the pre-release
// (alpha 1-299, beta 300-599, rc 600-898, the release itself 999), so 0.1.0-alpha.28 is
// 100028 and 0.1.0 is 100999.
const STAGES = { alpha: 0, beta: 300, rc: 600 };
function versionCode(version) {
  const m = /^(\d+)\.(\d+)\.(\d+)(?:-(alpha|beta|rc)\.(\d+))?$/u.exec(version);
  if (!m) return 1;
  const [, major, minor, patch, stage, n] = m;
  const pre = stage ? STAGES[stage] + Number(n) : 999;
  return Number(major) * 10_000_000 + Number(minor) * 100_000 + Number(patch) * 1_000 + pre;
}

// Signs a release build with the upload key named in ~/.gradle/gradle.properties
// (SOUNDTAP_UPLOAD_*), kept out of the repository; without one it stays signed for debugging,
// which Play refuses.
const UPLOAD_SIGNING = `
        release {
            if (project.hasProperty('SOUNDTAP_UPLOAD_STORE_FILE')) {
                storeFile file(SOUNDTAP_UPLOAD_STORE_FILE)
                storePassword SOUNDTAP_UPLOAD_STORE_PASSWORD
                keyAlias SOUNDTAP_UPLOAD_KEY_ALIAS
                keyPassword SOUNDTAP_UPLOAD_KEY_PASSWORD
            }
        }`;

function withUploadSigning(config) {
  return withAppBuildGradle(config, (mod) => {
    let gradle = mod.modResults.contents;
    if (!gradle.includes('SOUNDTAP_UPLOAD_STORE_FILE')) {
      gradle = gradle.replace(/(signingConfigs \{\n\s+debug \{[^}]*\})/u, `$1${UPLOAD_SIGNING}`);
      gradle = gradle.replace(
        /(release \{\n(?:\s*\/\/[^\n]*\n)*\s*)signingConfig signingConfigs\.debug/u,
        "$1signingConfig project.hasProperty('SOUNDTAP_UPLOAD_STORE_FILE') ? signingConfigs.release : signingConfigs.debug"
      );
    }
    mod.modResults.contents = gradle;
    return mod;
  });
}

module.exports = ({ config }) => {
  const version = releaseVersion(config.version);
  return withUploadSigning({
    ...config,
    version,
    android: { ...config.android, versionCode: versionCode(version) },
  });
};
