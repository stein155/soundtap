// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//! Finds SoundTap speakers on the local network: they publish `_soundtap._tcp` with the TXT
//! strings id, name and model (ADR 0043). The web view asks through the `find_speakers`
//! command, as the phone app asks Bonjour or `NsdManager`.

use std::time::{Duration, Instant};

use mdns_sd::{ServiceDaemon, ServiceEvent};
use serde::Serialize;

const SERVICE: &str = "_soundtap._tcp.local.";
// How long one search listens at most.
const LONGEST: Duration = Duration::from_secs(10);

/// A speaker as the search found it: its IPv4 address and HTTP port, as the app's own
/// discovery reports it (`native/discovery.ts` in app/frontend).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Found {
    pub ip: String,
    pub port: u16,
    pub id: String,
    pub name: String,
    pub model: String,
}

fn listen(for_ms: u64) -> Result<Vec<Found>, String> {
    let daemon = ServiceDaemon::new().map_err(|e| e.to_string())?;
    let events = daemon.browse(SERVICE).map_err(|e| e.to_string())?;
    let end = Instant::now() + Duration::from_millis(for_ms).min(LONGEST);
    let mut found: Vec<Found> = Vec::new();
    while let Ok(event) = events.recv_deadline(end) {
        let ServiceEvent::ServiceResolved(info) = event else {
            continue;
        };
        // soundtapd's registry and device proxy are IPv4 only (ADR 0043).
        let Some(ip) = info.get_addresses_v4().into_iter().min() else {
            continue;
        };
        let ip = ip.to_string();
        if found.iter().any(|f| f.ip == ip) {
            continue;
        }
        let text = |key: &str| {
            info.get_property_val_str(key)
                .unwrap_or_default()
                .to_owned()
        };
        let name = Some(text("name"))
            .filter(|n| !n.is_empty())
            .unwrap_or_else(|| {
                info.get_fullname()
                    .split('.')
                    .next()
                    .unwrap_or_default()
                    .to_owned()
            });
        found.push(Found {
            ip,
            port: info.get_port(),
            id: text("id"),
            name,
            model: text("model"),
        });
    }
    // The daemon's own thread ends with it; a failed shutdown leaves nothing to clean up.
    let _ = daemon.shutdown();
    Ok(found)
}

/// The SoundTap speakers that answer within `for_ms` milliseconds (at most ten seconds).
///
/// # Errors
///
/// When the network cannot be searched: no interface, or the mDNS socket is refused.
#[tauri::command]
pub async fn find_speakers(for_ms: u64) -> Result<Vec<Found>, String> {
    tauri::async_runtime::spawn_blocking(move || listen(for_ms))
        .await
        .map_err(|e| e.to_string())?
}
