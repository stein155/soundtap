// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//! Opens the UI's links in the system's browser. A web view asks for a new window for a link
//! with `target="_blank"` or a `window.open`, and Tauri refuses one by default: such a link did
//! nothing. The page itself gets no permission to open anything.

use tauri::webview::{NewWindowFeatures, NewWindowResponse};
use tauri::{Runtime, Url};

/// Answers the web view's request for a new window: the browser gets a web page's address, and
/// the app never opens a second window.
pub fn in_browser<R: Runtime>(url: &Url, _: &NewWindowFeatures) -> NewWindowResponse<R> {
    hand_over(url, |address| {
        // Off the window's own thread: a launcher may take a moment to answer.
        tauri::async_runtime::spawn_blocking(move || {
            if let Err(e) = open::that_detached(&address) {
                eprintln!("{address} did not open in the browser: {e}");
            }
        });
    });
    NewWindowResponse::Deny
}

// Only web addresses: a system opens a file or runs a program for others (file:, smb:, ms-*:).
fn hand_over(url: &Url, open: impl FnOnce(String)) {
    if matches!(url.scheme(), "http" | "https") {
        open(url.to_string());
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn opened(address: &str) -> Option<String> {
        let mut got = None;
        hand_over(&address.parse().unwrap(), |a| got = Some(a));
        got
    }

    #[test]
    fn web_addresses_go_to_the_browser_as_they_are() {
        for address in [
            "https://github.com/stein155/soundtap-homeassistant",
            "http://soundtap.local/api/docs",
            "https://open.spotify.com/search/a%20%26%20b?x=1&y=%22#top",
        ] {
            assert_eq!(opened(address).as_deref(), Some(address));
        }
    }

    #[test]
    fn nothing_else_is_opened() {
        for address in [
            "file:///etc/passwd",
            "smb://192.168.1.20/share",
            "ms-settings:network",
            "javascript:alert(1)",
            "about:blank",
            "tauri://localhost/index.html",
        ] {
            assert_eq!(opened(address), None, "{address}");
        }
    }

    // The window is made in lib.rs, where the handler is set. One that Tauri makes from the
    // configuration would open no links, and take the label the other needs.
    #[test]
    fn no_configuration_makes_the_window_itself() {
        for (system, text) in [
            ("every", include_str!("../tauri.conf.json")),
            ("linux", include_str!("../tauri.linux.conf.json")),
            ("macos", include_str!("../tauri.macos.conf.json")),
            ("windows", include_str!("../tauri.windows.conf.json")),
        ] {
            let config: serde_json::Value = serde_json::from_str(text).unwrap();
            let windows = config["app"]["windows"].as_array().unwrap();
            assert_eq!(windows.len(), 1, "{system}");
            assert_eq!(windows[0]["create"], false, "{system}");
        }
    }
}
