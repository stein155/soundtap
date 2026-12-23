# 0141. One React Native UI for the web, Android and iOS

Status: accepted — 2026-12-11

## Context

Owners control SoundTap from the web UI that every speaker serves (`app/frontend`), also as a
home-screen app (PWA). The owner wants an app for Android and iOS that is that UI one to one and
feels native, without a WebView, and in the end one UI instead of two. The apps also need what
the web cannot do: finding speakers on the network, and moving a stock SoundTouch speaker to
SoundTap.

The web UI is React drawn with the DOM: styled-components, CSS files, react-aria for focus,
keyboard and screen readers. React Native cannot draw that.

soundtapd refuses a mutating request whose Origin is not a page that speaker served
([ADR 0113](0113-threat-model.md)); a request without an Origin, which is what a native HTTP
client sends, passes.

## Decision

### Only React Native

The UI is written with React Native's primitives (View, Text, Pressable, StyleSheet), once, in
`app/frontend`. The phone apps draw it with React Native; the speaker's web UI and PWA draw it
with react-native-web. The DOM UI goes: react-aria, styled-components and the CSS files are
removed once nothing uses them any more. The logic under `lib/` and `hooks/` stays as it is.

`app/frontend` is one Expo project. `src/native/` is what only the apps have: finding speakers
with mDNS through `react-native-zeroconf` (`_soundtap._tcp`, [ADR 0043](0043-mdns-through-avahi.md))
or an address typed in, and the screen that moves a stock SoundTouch speaker to SoundTap.

### The desktop too

macOS, Windows and Linux get the same UI: the web page's react-native-web build in a Tauri
window ([ADR 0143](0143-desktop-app-with-tauri.md)). Nothing in the components may assume a
phone: what differs per platform goes through `Platform.OS` or a platform file next to the
shared one (`.desktop.tsx` for the desktop app, like `.native.tsx` for the phone apps).

### One app, a shell per platform

`src/App.tsx` is SoundTap on both: the web page a speaker serves and the phone app render the
same root, pages, sheets and layers. What differs is only how it starts, in `src/shell/`: the
app finds its speaker through a gateway (`Gateway.native.tsx`) where the web page talks to the
speaker that served it (`Gateway.tsx`, which also opens the setup page on the speaker's own
access point); the app's splash fades into the app where the web page's launch screen is
`index.html`'s; the app loads its fonts and preferences first (`boot.native.ts`).

Pages (`molecules/Sheet`) and layers (`molecules/SheetModal`: sheets, the drawer, dialogs) are
one React Native component each, with React Native's Animated for their motion and its
responder system for a finger that pulls them away. Only where a layer lives is the
platform's: a window of its own in the app (`SheetModal/host.native.tsx`), an element over the
page on the web that hides the rest from screen readers and keeps Tab inside
(`SheetModal/host.tsx`).

Every window in the app is `ui/Window`. On Android it is React Native's `Modal`. iOS presents
one modal at a time and drops a second without a word, so a sheet over the player never
opened; there it is a full-window overlay of `react-native-screens`, of which any number stack
and the last one opened lies on top. What has to show over every sheet (`ui/Above`: a toast,
the press prompt) is such an overlay too.

### The web build stays Vite

Expo can export the web UI too (`expo export --platform web`), and the code builds with it
unchanged. It was measured on 2026-12-11: the first page loads 251 kB gzip (233 kB with
Expo's tree shaking), against 210 kB from Vite and a budget of 215 kB, because Metro bundles
react-native-web whole and wraps every module. Vite stays the web's bundler, for the same
React Native code; the apps are built by Expo's Metro. That is a build choice, not a second UI.

Where web and app need different code, the app's side is a `.native.ts(x)` file next to the
web's. Metro takes it, Vite never sees it. These are platform adapters, not screens: storage,
saving a file, the page title, keyboard focus and keys, the browser's back, images and their
pixels, svg, the form controls each platform has of its own (a time field, a choice list), and
the theme's values:

- `ui/tokens.native.ts`: the colours as values, where the web has the CSS variables of
  `theme/GlobalStyle.ts`; Montserrat as a file per weight; no safe-area `env()`.
- `lib/i18n/index.native.ts`: every language bundled, where the web loads one when it is chosen.
- `components/atoms/Icon/index.native.tsx` and `components/molecules/ModelArt/index.native.tsx`:
  the same drawings, turned into react-native-svg by `ui/svg.native.tsx`.

Converting a component must not change one pixel of the web UI. Every screen is photographed
against the demo speaker in the pinned Playwright image and compared with reference shots
(`e2e/visual.spec.mjs`), next to the unit and end-to-end tests. The reference shots are the
UI's design as it holds now: a conversion is held to them, and they are only taken again
(`make update-e2e-screens`) on purpose, when an ADR changes the design, as
[ADR 0142](0142-ui-rules.md) does. The PWA keeps working as it does (`e2e/pwa.spec.mjs`).

The web typechecks the components against a small declaration of what it uses from React Native
(`ui/react-native.d.ts`), because React Native's own types declare phone globals such as the
timers; the apps check them against the full types (`tsconfig.app.json`).

Alternatives that lost: native screens that copy the web UI's look (two UIs that drift apart);
the web UI in a WebView or Capacitor (not native, and not wanted in the app); Flutter or Kotlin
and Swift (nothing shared with the web); the web UI as Expo DOM components (they run under the
app's origin, so soundtapd refuses every write); keeping the DOM UI next to React Native (two
UIs again).

## Consequences

- The web UI and the apps cannot drift apart: there is one UI. What is left of the web's own
  stylesheet (`theme/`) is the theme's CSS variables (the dark theme is a second set of values),
  the document's reset, and a few rules React Native has no style for (a search field's own
  clear button, a container query for now playing's cover).
- react-native-web is a chunk of its own on the web (`vite.config.mjs`), next to React: an app
  update leaves it in the browser's cache. With react-aria and styled-components gone, the
  first load is 210.5 kB gzip, within the 215 kB budget of `scripts/bundle-budget.mjs`.
- Focus handling, keyboard use and screen readers that react-aria gave the web UI have to be
  rebuilt; that is where the UI can get worse without a screenshot showing it.
- A new web UI reaches the speakers with a firmware update, a new app with an app update.
- The app follows a change of the phone's theme: it reloads itself in the new one
  (`hooks/useThemeMode.native.ts`).
- The app's own strings exist in 25 languages (`native/appMessages.ts`); a language without its
  own line shows English.
- Not yet decided: how the apps are signed and distributed, and their
  `THIRD_PARTY_LICENSES.txt`.

## Code

- `app/frontend/src/App.tsx`
- `app/frontend/src/shell/`
- `app/frontend/src/components/molecules/Sheet/index.tsx`
- `app/frontend/src/components/molecules/SheetModal/`
- `app/frontend/src/ui/`
- `app/frontend/src/native/`
- `app/frontend/src/components/organisms/TopBar/index.tsx`
- `app/frontend/src/components/organisms/SpeakerBar/index.tsx`
- `app/frontend/src/lib/i18n/index.native.ts`
- `app/frontend/app.json`
- `app/frontend/metro.config.js`
- `app/frontend/tsconfig.app.json`
- `app/frontend/vite.config.mjs`
- `app/frontend/scripts/bundle-budget.mjs`
- `app/frontend/e2e/visual.spec.mjs`
