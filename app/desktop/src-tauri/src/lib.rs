// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The web view sends its requests to speakers through the HTTP plugin (src/desktop/http.ts in
// app/frontend), so they leave from here.
/// Opens the app's window and runs until it closes.
///
/// # Panics
///
/// When Tauri cannot start: no window system, or a broken `tauri.conf.json`.
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_http::init())
        .run(tauri::generate_context!())
        .expect("SoundTap could not start");
}
