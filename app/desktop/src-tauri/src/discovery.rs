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
    let found = collect_events(|| events.recv_deadline(end).ok().map(found_event));
    // The daemon's own thread ends with it; a failed shutdown leaves nothing to clean up.
    let _ = daemon.shutdown();
    Ok(found)
}

fn collect_events(mut next: impl FnMut() -> Option<Option<Found>>) -> Vec<Found> {
    let mut found: Vec<Found> = Vec::new();
    while let Some(event) = next() {
        let Some(speaker) = event else {
            continue;
        };
        if !found.iter().any(|f| f.ip == speaker.ip) {
            found.push(speaker);
        }
    }
    found
}

fn found_event(event: ServiceEvent) -> Option<Found> {
    let ServiceEvent::ServiceResolved(info) = event else {
        return None;
    };
    // soundtapd's registry and device proxy are IPv4 only (ADR 0043).
    let ip = info.get_addresses_v4().into_iter().min()?.to_string();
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
    Some(Found {
        ip,
        port: info.get_port(),
        id: text("id"),
        name,
        model: text("model"),
    })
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

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc;

    #[test]
    fn duplicate_addresses_keep_first_and_closed_channel_ends_search() {
        let (sender, receiver) = mpsc::channel();
        sender.send(None).unwrap();
        for (name, port) in [("First", 80), ("Second", 8080)] {
            sender
                .send(Some(Found {
                    ip: "192.168.1.5".to_owned(),
                    port,
                    id: String::new(),
                    name: name.to_owned(),
                    model: String::new(),
                }))
                .unwrap();
        }
        drop(sender);
        let found = collect_events(|| receiver.recv().ok());
        assert_eq!(found.len(), 1);
        assert_eq!(found[0].name, "First");
        assert_eq!(found[0].port, 80);
    }
}
