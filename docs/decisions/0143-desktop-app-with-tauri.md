# 0143. The desktop app is the web UI in a Tauri window

Status: accepted — 2026-12-21 (proposed 2026-12-18)

## Context

Owners asked for SoundTap on macOS, Windows and Linux, not only in a browser tab. The UI is one
React Native codebase for the web, Android and iOS ([ADR 0141](0141-one-react-native-ui.md)),
and its web build is react-native-web. React Native's own desktop ports (react-native-windows
and react-native-macos) cover two of the three systems, each with its own native modules and
release rhythm, and Expo supports neither. Linux has no React Native port that is maintained.

## Decision

The desktop app is the web UI's react-native-web build (`vite build --mode desktop`) in a
Tauri 2 window. A `.desktop.ts(x)` file replaces a web file where the desktop differs: the way in
(`shell/Gateway.desktop.tsx`, which finds speakers with an mDNS search in Rust and remembers the
last one), the window's own title bar, and the window buttons on Windows and Linux. The rest is
the web UI as it is.

In a wide window the menu stands beside the page (UX choice 33): a sidebar from 1100 px, a rail
of icons with tooltips from 720 px, the drawer below that. This holds for the web UI and the
apps too. Each system keeps its own title bar: macOS's traffic lights over the menu, Windows'
buttons on the right, GNOME's round ones on Linux.

`.github/workflows/desktop.yml` builds the macOS (universal `.dmg`), Windows (NSIS `-setup.exe`)
and Linux (`.AppImage`, `.deb`) apps on every push that changes the desktop app's own files (its
tree, the web UI's desktop-only sources, its lockfiles, build setup and workflow; not every web UI
change, owner decision 2026-12-25), and adds them to every release through `release-all.yml`,
beside the speaker release and not before it: a failing desktop
build never holds back a speaker release (owner decision, 2026-12-18). They are not signed yet;
macOS gets an ad-hoc signature.

A link opens in the system's browser. The web view asks for a new window for one, which Tauri
refuses by default; `src/links.rs` answers that request and hands http and https addresses, and
nothing else, to the system through the `open` crate (MIT). One place in Rust covers every link the
web UI has, without a desktop version of any component, and the page gets no permission to open
things. `tauri-plugin-opener` does the same with a script in the page and such a permission, but
react-native-web stops the clicks that script waits for.

Alternatives that lost: react-native-windows and react-native-macos (two more native targets,
no Linux, no Expo); Electron (the same web build with a whole Chromium in every download, over
100 MB); only the browser (no app in the Dock or Start menu, and no network search,
so `soundtap.local` has to work).

## Consequences

- A change to the web UI reaches the desktop apps without more work; a desktop-only change is a
  `.desktop` file, as a native-only one is a `.native` file.
- The window is the system's own web view (WebKit on macOS and Linux, WebView2 on Windows), so a
  CSS feature must work in Safari's engine, as it already must for iOS.
- Installing SoundTap on a Bose speaker stays the Android app's and the web installer's: the
  desktop app has no step that joins the speaker's setup network yet.
- Unsigned apps ask once before the first start (README, Desktop app). Signing needs an Apple
  Developer account and, for no SmartScreen warning, a Windows certificate or the Microsoft
  Store.
- Windows also gets an MSIX of the same `SoundTap.exe` (`app/desktop/msix`) for the Microsoft
  Store, which signs it: "SoundTap for SoundTouch", as plain "SoundTap" was taken there. The Start
  menu and the window still say SoundTap. `store.yml` submits it with every alpha (RELEASING.md).

## Code

- `app/desktop/src-tauri/`: the Tauri app; `src/discovery.rs`: the speaker search
  (`find_speakers`); `src/links.rs`: links to the browser; `tauri.*.conf.json`: the window per
  system, which `src/lib.rs` makes (`"create": false`).
- `app/frontend/src/shell/Gateway.desktop.tsx`, `app/frontend/src/shell/gatewayParts.tsx`: the
  way in, shared with the phone app's.
- `app/frontend/src/ui/useNav.ts`, `app/frontend/src/components/organisms/DrawerMenu/`: the
  menu beside the page.
- `app/frontend/src/shell/WindowControls.desktop.tsx`, `app/frontend/src/shell/TitleStrip.desktop.tsx`,
  `app/frontend/src/ui/windowTop.ts`: the title bars.
- `.github/workflows/desktop.yml`: the builds and the release assets.
