// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

mod discovery;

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
        .run(tauri::generate_context!())
        .expect("SoundTap could not start");
}
