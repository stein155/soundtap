// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The phone app's Expo config: app.json, with the version of the SoundTap release it is built
// from, and release builds signed with the Play upload key when this machine holds one.
const { execFileSync } = require('node:child_process');
const { copyFileSync, mkdirSync } = require('node:fs');
const { join } = require('node:path');
const { makeFeaturesOptional } = require('./tv-features');
const { tagOf, withWidgets } = require('./widget-config');
const localNetwork = require('./src/native/localNetwork.json');
const {
  AndroidConfig,
  withAndroidManifest,
  withAppBuildGradle,
  withDangerousMod,
  withMainActivity,
  withMainApplication,
} = require('expo/config-plugins');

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

// A TV's remote moves the focus as Android itself does. React Native's own search, for a
// row a list has not drawn, first looks inside the list a press leaves: left from a tile or
// a row went to another tile, never to the menu beside the page. Android's search already
// scrolls a list to its next rows, so a TV goes without React Native's.
function withRemoteFocus(config) {
  return withMainApplication(config, (mod) => {
    let kt = mod.modResults.contents;
    if (kt.includes('SoundTapRemoteFocus')) return mod;
    kt = kt.replace(
      'import android.app.Application\n',
      `import android.app.Application
import android.app.UiModeManager
import android.content.Context
import com.facebook.react.internal.featureflags.ReactNativeFeatureFlags
import com.facebook.react.internal.featureflags.ReactNativeFeatureFlagsOverrides_RNOSS_Canary_Android
import com.facebook.react.internal.featureflags.ReactNativeFeatureFlagsOverrides_RNOSS_Experimental_Android
import com.facebook.react.internal.featureflags.ReactNativeFeatureFlagsOverrides_RNOSS_Stable_Android
import com.facebook.react.internal.featureflags.ReactNativeFeatureFlagsProvider
`
    );
    kt = kt.replace(
      '    loadReactNative(this)\n',
      `    loadReactNative(this)
    // SoundTapRemoteFocus: the flags load() set, with Android's own focus search on a TV.
    if ((getSystemService(Context.UI_MODE_SERVICE) as UiModeManager).currentModeType ==
      Configuration.UI_MODE_TYPE_TELEVISION
    ) {
      val flags = when (DefaultNewArchitectureEntryPoint.releaseLevel) {
        ReleaseLevel.EXPERIMENTAL -> ReactNativeFeatureFlagsOverrides_RNOSS_Experimental_Android()
        ReleaseLevel.CANARY -> ReactNativeFeatureFlagsOverrides_RNOSS_Canary_Android()
        ReleaseLevel.STABLE -> ReactNativeFeatureFlagsOverrides_RNOSS_Stable_Android()
      }
      ReactNativeFeatureFlags.dangerouslyForceOverride(RemoteFocus(flags))
    }
`
    );
    kt += `
private class RemoteFocus(flags: ReactNativeFeatureFlagsProvider) :
  ReactNativeFeatureFlagsProvider by flags {
  override fun enableCustomFocusSearchOnClippedElementsAndroid(): Boolean = false
}
`;
    mod.modResults.contents = kt;
    return mod;
  });
}

// Google TV and Android TV (Play's TV requirements): a launcher activity the TV home screen
// lists, a banner, and no hard need for a touch screen or the leanback UI, so the one APK
// stays on phones and tablets.
function withTelevision(config) {
  config = withAndroidManifest(config, (mod) => {
    const manifest = mod.modResults.manifest;
    manifest['uses-feature'] = makeFeaturesOptional(manifest['uses-feature'] ?? []);
    const app = AndroidConfig.Manifest.getMainApplicationOrThrow(mod.modResults);
    app.$['android:banner'] = '@drawable/tv_banner';
    const main = AndroidConfig.Manifest.getMainActivityOrThrow(mod.modResults);
    const filters = (main['intent-filter'] ??= []);
    const tv = 'android.intent.category.LEANBACK_LAUNCHER';
    if (!filters.some((f) => f.category?.some((c) => c.$['android:name'] === tv)))
      filters.push({
        action: [{ $: { 'android:name': 'android.intent.action.MAIN' } }],
        category: [{ $: { 'android:name': tv } }],
      });
    return mod;
  });
  // The banner is 320 x 180 dp: 640 x 360 px, the xhdpi bucket.
  config = withDangerousMod(config, [
    'android',
    (mod) => {
      const res = join(mod.modRequest.platformProjectRoot, 'app/src/main/res/drawable-xhdpi');
      mkdirSync(res, { recursive: true });
      copyFileSync(
        join(mod.modRequest.projectRoot, 'assets/tv-banner.png'),
        join(res, 'tv_banner.png')
      );
      return mod;
    },
  ]);
  config = withRemoteFocus(config);
  // The activity is locked to portrait for phones. A tablet turns, and a TV is always
  // landscape.
  return withMainActivity(config, (mod) => {
    let kt = mod.modResults.contents;
    if (!kt.includes('SoundTapScreen')) {
      kt = kt.replace(
        'import android.os.Bundle\n',
        `import android.app.UiModeManager
import android.content.Context
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import android.os.Bundle
`
      );
      kt = kt.replace(
        '    super.onCreate(null)\n  }\n',
        `    super.onCreate(null)
    // SoundTapScreen: phones stay in portrait, as the manifest says.
    if (isTelevision(this) || isTablet()) {
      requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_FULL_USER
    }
  }

  // Android's own "large" screen class (at least 480 x 640 dp), which a 7-inch tablet is;
  // smallestScreenWidthDp lands just under 600 on some of them.
  private fun isTablet(): Boolean =
    (resources.configuration.screenLayout and Configuration.SCREENLAYOUT_SIZE_MASK) >=
      Configuration.SCREENLAYOUT_SIZE_LARGE

  private fun isTelevision(context: Context): Boolean =
    (context.getSystemService(Context.UI_MODE_SERVICE) as UiModeManager).currentModeType ==
      Configuration.UI_MODE_TYPE_TELEVISION
`
      );
    }
    mod.modResults.contents = kt;
    return mod;
  });
}

// iOS asks for the local network with app.json's reason, in English alone unless the app holds
// the reason in the phone's language: here it does, in every language of the app.
const locales = Object.fromEntries(
  Object.entries(localNetwork).map(([lang, text]) => [
    tagOf(lang),
    { ios: { NSLocalNetworkUsageDescription: text } },
  ])
);

module.exports = ({ config }) => {
  const version = releaseVersion(config.version);
  return withWidgets(
    withTelevision(
      withUploadSigning({
        ...config,
        version,
        locales: { ...config.locales, ...locales },
        android: { ...config.android, versionCode: versionCode(version) },
      })
    )
  );
};
