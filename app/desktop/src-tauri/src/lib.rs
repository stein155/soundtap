// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

mod discovery;
mod links;

use tauri::WebviewWindowBuilder;

// The web view sends its requests to speakers through the HTTP plugin (src/desktop/http.ts in
// app/frontend), so they leave from here, and finds speakers through mDNS (discovery.rs).
/// Opens the app's window and runs until it closes.
///
/// # Panics
///
/// When Tauri cannot start: no window system, or a broken `tauri.conf.json`.
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_http::init())
        .invoke_handler(tauri::generate_handler![discovery::find_speakers])
        .setup(|app| {
            // The windows tauri.conf.json describes, made here: only a builder takes the handler
            // for links (links.rs).
            for window in &app.config().app.windows {
                let builder = WebviewWindowBuilder::from_config(app, window)?
                    .on_new_window(|url, features| links::in_browser(&url, &features));
                // macOS's web view drops a download no handler takes, such as the support
                // bundle: it goes to the Downloads folder, as Windows and Linux do by themselves.
                #[cfg(target_os = "macos")]
                let builder = builder.on_download(|_, _| true);
                builder.build()?;
            }
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("SoundTap could not start");
}

#[cfg(test)]
mod scope_tests {
    use urlpattern::{UrlPattern, UrlPatternInit, UrlPatternMatchInput};

    #[test]
    fn capability_matches_speakers_and_excludes_other_hosts() {
        let config: serde_json::Value =
            serde_json::from_str(include_str!("../capabilities/default.json")).unwrap();
        let allow = config["permissions"].as_array().unwrap().last().unwrap()["allow"]
            .as_array()
            .unwrap();
        let patterns: Vec<_> = allow
            .iter()
            .map(|entry| {
                let mut init = UrlPatternInit::parse_constructor_string::<regex::Regex>(
                    entry["url"].as_str().unwrap(),
                    None,
                )
                .unwrap();
                init.pathname = Some("*".to_owned());
                init.search = Some("*".to_owned());
                init.hash = Some("*".to_owned());
                UrlPattern::<regex::Regex>::parse(init, urlpattern::UrlPatternOptions::default())
                    .unwrap()
            })
            .collect();
        let allowed = |address: &str| {
            let url = url::Url::parse(address).unwrap();
            patterns.iter().any(|pattern| {
                pattern
                    .test(UrlPatternMatchInput::Url(url.clone()))
                    .unwrap()
            })
        };
        for address in [
            "http://soundtap.local/api/version",
            "http://kitchen.local:8080/api/version",
            "http://192.168.1.20/api/version",
            "http://10.1.2.3:8090/info",
            "http://172.31.0.2:8080/api/version",
            "http://169.254.1.2/api/version",
            "http://192.0.2.1:17008/update.html",
            "http://[fd00::5]/api/version",
            "http://[fe80::5]:8080/api/version",
        ] {
            assert!(allowed(address), "{address}");
        }
        for address in [
            "http://example.com/",
            "http://10.evil.example/",
            "http://kitchen.lan/",
            "http://evil.local.example.com/",
            "http://172.32.0.1/",
            "http://127.0.0.1/",
            "http://100.64.0.1/",
            "http://[2001:db8::1]/",
            "https://github.com/",
        ] {
            assert!(!allowed(address), "{address}");
        }
    }
}
